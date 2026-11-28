// Command dac renders the Perses dashboard for drbrain's observability stack.
//
// It is a standalone Go module so the Perses SDK never enters the drbrain
// server build. Run it through `just perses-build`; the generated JSON is
// applied with `just perses-apply`.
package main

import (
	"flag"

	"github.com/perses/perses/go-sdk"
	"github.com/perses/perses/go-sdk/common"
	"github.com/perses/perses/go-sdk/dashboard"
	"github.com/perses/perses/go-sdk/panel"
	panelgroup "github.com/perses/perses/go-sdk/panel-group"
	bar "github.com/perses/plugins/barchart/sdk/go"
	"github.com/perses/plugins/prometheus/sdk/go/query"
	stat "github.com/perses/plugins/statchart/sdk/go"
	timeseries "github.com/perses/plugins/timeserieschart/sdk/go"
)

const project = "drbrain"

func main() {
	flag.Parse()
	exec := sdk.NewExec()

	builder, buildErr := dashboard.New("drbrain-graphql",
		dashboard.ProjectName(project),
		dashboard.Name("DrBrain GraphQL"),
		dashboard.Description("GraphQL operation throughput and host health from Prometheus."),
		dashboard.DurationAsString("1h"),
		dashboard.RefreshIntervalAsString("30s"),

		dashboard.AddPanelGroup("Operations",
			panelgroup.PanelsPerLine(2),
			panelgroup.Collapsed(false),
			panelgroup.PanelHeight(4),
			panelgroup.AddPanel("Operations per second",
				stat.Chart(),
				panel.AddQuery(query.PromQL(`sum(rate(drbrain_graphql_operations_total[1m]))`)),
			),
			panelgroup.AddPanel("In flight",
				stat.Chart(),
				panel.AddQuery(query.PromQL(`sum(drbrain_graphql_operations_in_flight)`)),
			),
		),

		dashboard.AddPanelGroup("Throughput",
			panelgroup.PanelsPerLine(1),
			panelgroup.Collapsed(false),
			panelgroup.AddPanel("Operations per second by type and outcome",
				timeseries.Chart(
					timeseries.WithVisual(timeseries.Visual{Display: timeseries.LineDisplay}),
				),
				panel.AddQuery(query.PromQL(`sum by (type, outcome) (rate(drbrain_graphql_operations_total[1m]))`)),
			),
		),

		dashboard.AddPanelGroup("Mutations",
			panelgroup.PanelsPerLine(1),
			panelgroup.Collapsed(false),
			panelgroup.PanelHeight(8),
			panelgroup.AddPanel("Mutations since process start by operation",
				bar.Chart(
					bar.WithOrientation(bar.HorizontalOrientation),
					bar.SortingBy(bar.DescSort),
					bar.WithGroupBy([]string{"operation"}),
					bar.WithStacked(true),
					bar.Format(common.Format{Unit: new(string(common.DecimalUnit))}),
				),
				panel.AddQuery(query.PromQL(
					`sum by (operation, outcome) (drbrain_graphql_mutations_total)`,
					query.Instant(true),
				)),
			),
			panelgroup.AddPanel("Mutations in selected range by operation",
				bar.Chart(
					bar.WithOrientation(bar.HorizontalOrientation),
					bar.SortingBy(bar.DescSort),
					// Bars per mutation field, stacked ok/error so a failing
					// mutation stays visible instead of hiding in the total.
					bar.WithGroupBy([]string{"operation"}),
					bar.WithStacked(true),
					bar.Format(common.Format{Unit: new(string(common.DecimalUnit))}),
				),
				panel.AddQuery(query.PromQL(
					`sum by (operation, outcome) (increase(drbrain_graphql_mutations_total[$__range_ms]))`,
					query.Instant(true),
				)),
			),
			panelgroup.AddPanel("Mutations per second by operation",
				timeseries.Chart(
					timeseries.WithVisual(timeseries.Visual{Display: timeseries.LineDisplay}),
				),
				panel.AddQuery(query.PromQL(`sum by (operation, outcome) (rate(drbrain_graphql_mutations_total[1m]))`)),
			),
		),

		dashboard.AddPanelGroup("Latency",
			panelgroup.PanelsPerLine(1),
			panelgroup.Collapsed(false),
			panelgroup.AddPanel("p95 operation duration",
				timeseries.Chart(
					timeseries.WithVisual(timeseries.Visual{Display: timeseries.LineDisplay}),
				),
				panel.AddQuery(query.PromQL(`histogram_quantile(0.95, sum by (le, type) (rate(drbrain_graphql_operation_duration_seconds_bucket[5m])))`)),
			),
		),

		dashboard.AddPanelGroup("Host",
			panelgroup.PanelsPerLine(2),
			panelgroup.Collapsed(false),
			panelgroup.AddPanel("Go goroutines",
				timeseries.Chart(
					timeseries.WithVisual(timeseries.Visual{Display: timeseries.LineDisplay}),
				),
				panel.AddQuery(query.PromQL("go_goroutines")),
			),
			panelgroup.AddPanel("Process CPU",
				timeseries.Chart(
					timeseries.WithVisual(timeseries.Visual{Display: timeseries.LineDisplay}),
				),
				panel.AddQuery(query.PromQL("rate(process_cpu_seconds_total[1m])")),
			),
		),
	)
	exec.BuildDashboard(builder, buildErr)
}
