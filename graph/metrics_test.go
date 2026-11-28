package graph

import (
	"context"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// finishOnce returns a ResponseHandler that yields one response and then ends,
// which is how gqlgen drives a query or mutation.
func finishOnce(resp *graphql.Response) graphql.ResponseHandler {
	done := false
	return func(context.Context) *graphql.Response {
		if done {
			return nil
		}
		done = true
		return resp
	}
}

func gatherValue(t *testing.T, reg *prometheus.Registry, family string) *dto.MetricFamily {
	t.Helper()
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	for _, f := range families {
		if f.GetName() == family {
			return f
		}
	}
	t.Fatalf("%s was not gathered", family)
	return nil
}

func TestOperationMetricsCountsEachOperationOnce(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := newOperationMetrics(reg)

	opCtx := &graphql.OperationContext{Operation: &ast.OperationDefinition{Operation: ast.Query}}
	ctx := graphql.WithOperationContext(context.Background(), opCtx)

	run := func(resp *graphql.Response) {
		h := m.around(ctx, func(context.Context) graphql.ResponseHandler {
			return finishOnce(resp)
		})
		for {
			if h(ctx) == nil {
				return
			}
		}
	}

	run(&graphql.Response{})
	run(&graphql.Response{Errors: gqlerror.List{{Message: "boom"}}})

	total := gatherValue(t, reg, "drbrain_graphql_operations_total")
	got := map[string]float64{}
	for _, metric := range total.GetMetric() {
		labels := map[string]string{}
		for _, l := range metric.GetLabel() {
			labels[l.GetName()] = l.GetValue()
		}
		got[labels["type"]+"/"+labels["outcome"]] = metric.GetCounter().GetValue()
	}
	if got["query/ok"] != 1 || got["query/error"] != 1 {
		t.Fatalf("counters = %v, want query/ok=1 query/error=1", got)
	}

	inFlight := gatherValue(t, reg, "drbrain_graphql_operations_in_flight")
	if v := inFlight.GetMetric()[0].GetGauge().GetValue(); v != 0 {
		t.Fatalf("in flight = %v, want 0 after completion", v)
	}
}

func TestOperationMetricsCountsSubscriptionOnceOnClose(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := newOperationMetrics(reg)

	opCtx := &graphql.OperationContext{Operation: &ast.OperationDefinition{Operation: ast.Subscription}}
	ctx := graphql.WithOperationContext(context.Background(), opCtx)

	responses := []*graphql.Response{{}, {}, nil}
	h := m.around(ctx, func(context.Context) graphql.ResponseHandler {
		i := 0
		return func(context.Context) *graphql.Response {
			r := responses[i]
			i++
			return r
		}
	})
	for h(ctx) != nil {
	}

	total := gatherValue(t, reg, "drbrain_graphql_operations_total")
	if v := total.GetMetric()[0].GetCounter().GetValue(); v != 1 {
		t.Fatalf("subscription counter = %v, want 1", v)
	}
}

func TestMutationMetricsCountRootFieldsOnly(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := newOperationMetrics(reg)

	fieldCtx := func(object, name string) context.Context {
		ctx := graphql.WithFieldContext(context.Background(), &graphql.FieldContext{
			Object: object,
			Field:  graphql.CollectedField{Field: &ast.Field{Name: name, Alias: name}},
		})
		return ctx
	}
	resolve := func(ctx context.Context, err error) {
		if _, got := m.field(ctx, func(context.Context) (any, error) { return nil, err }); got != err {
			t.Fatalf("middleware dropped the resolver error: %v", got)
		}
	}

	resolve(fieldCtx("Mutation", "deliveryMoveCar"), nil)
	resolve(fieldCtx("Mutation", "deliveryMoveCar"), nil)
	resolve(fieldCtx("Mutation", "deliveryBuyCar"), errors.New("no money"))
	// A query field and a nested field must not touch the mutation counter.
	resolve(fieldCtx("Query", "deliverySession"), nil)
	resolve(fieldCtx("Delivery_Session", "cars"), nil)

	series, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	got := map[string]float64{}
	for _, f := range series {
		if f.GetName() != "drbrain_graphql_mutations_total" {
			continue
		}
		for _, metric := range f.GetMetric() {
			labels := map[string]string{}
			for _, l := range metric.GetLabel() {
				labels[l.GetName()] = l.GetValue()
			}
			got[labels["operation"]+"/"+labels["outcome"]] = metric.GetCounter().GetValue()
		}
	}
	want := map[string]float64{
		"deliveryMoveCar/ok":   2,
		"deliveryBuyCar/error": 1,
	}
	if len(got) != len(want) {
		t.Fatalf("mutation series = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("mutation series = %v, want %v", got, want)
		}
	}
}
