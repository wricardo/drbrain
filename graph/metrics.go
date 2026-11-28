package graph

import (
	"context"
	"errors"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/prometheus/client_golang/prometheus"
)

// operationMetrics counts GraphQL operations at the unified handler, so every
// game is covered by one set of series. Rate over the counter answers "how many
// operations per second"; in-flight shows long-lived subscriptions.
//
// Labels stay low cardinality on purpose: operation names come from clients and
// would let one caller mint a series per query string. Per-mutation counts come
// from the schema instead (field middleware), so the label set is bounded by the
// root Mutation fields in graph/schema.graphqls, and aliases cannot multiply it.
type operationMetrics struct {
	total     *prometheus.CounterVec
	duration  *prometheus.HistogramVec
	inFlight  *prometheus.GaugeVec
	mutations *prometheus.CounterVec
}

// mutationObject is the parent type of every root mutation field.
const mutationObject = "Mutation"

func newOperationMetrics(reg *prometheus.Registry) *operationMetrics {
	m := &operationMetrics{
		total: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "drbrain_graphql_operations_total",
			Help: "GraphQL operations started at /graphql, labelled by operation type and final outcome.",
		}, []string{"type", "outcome"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "drbrain_graphql_operation_duration_seconds",
			Help:    "Wall time one GraphQL operation took, from start to its final response.",
			Buckets: prometheus.DefBuckets,
		}, []string{"type"}),
		inFlight: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "drbrain_graphql_operations_in_flight",
			Help: "GraphQL operations currently executing, including open subscriptions.",
		}, []string{"type"}),
		mutations: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "drbrain_graphql_mutations_total",
			Help: "Root GraphQL mutation fields resolved, labelled by schema field name and outcome.",
		}, []string{"operation", "outcome"}),
	}
	for _, c := range []prometheus.Collector{m.total, m.duration, m.inFlight, m.mutations} {
		if err := reg.Register(c); err != nil {
			var already prometheus.AlreadyRegisteredError
			if !errors.As(err, &already) {
				panic("graph: register operation metrics: " + err.Error())
			}
		}
	}
	return m
}

// operationType is the label value ("query", "mutation", "subscription");
// gqlgen resolves the operation before AroundOperations runs.
func operationType(ctx context.Context) string {
	if oc := graphql.GetOperationContext(ctx); oc != nil && oc.Operation != nil {
		return string(oc.Operation.Operation)
	}
	return "unknown"
}

// around is the AroundOperations middleware. A query or mutation drives the
// returned handler once; a subscription drives it until it returns nil, so the
// series is written once when the operation actually finishes.
func (m *operationMetrics) around(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
	typ := operationType(ctx)
	start := time.Now()
	m.inFlight.WithLabelValues(typ).Inc()

	failed := false
	done := false
	finish := func() {
		if done {
			return
		}
		done = true
		outcome := "ok"
		if failed {
			outcome = "error"
		}
		m.inFlight.WithLabelValues(typ).Dec()
		m.total.WithLabelValues(typ, outcome).Inc()
		m.duration.WithLabelValues(typ).Observe(time.Since(start).Seconds())
	}

	inner := next(ctx)
	return func(ctx context.Context) *graphql.Response {
		resp := inner(ctx)
		if resp == nil {
			finish()
			return nil
		}
		if len(resp.Errors) > 0 {
			failed = true
		}
		return resp
	}
}

// field is the AroundFields middleware. Only root mutation fields produce a
// series, so the label set is the schema's Mutation type; nested fields, query
// fields and aliases never add cardinality. An operation with several mutation
// fields counts each one, which is why this is separate from operations_total.
func (m *operationMetrics) field(ctx context.Context, next graphql.Resolver) (any, error) {
	fc := graphql.GetFieldContext(ctx)
	if fc == nil || fc.Object != mutationObject {
		return next(ctx)
	}
	res, err := next(ctx)
	outcome := "ok"
	if err != nil {
		outcome = "error"
	}
	m.mutations.WithLabelValues(fc.Field.Name, outcome).Inc()
	return res, err
}
