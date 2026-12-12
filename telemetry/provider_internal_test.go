package telemetry

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/stdout/stdoutmetric"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/telemetry/config"
)

var (
	errTraceShutdown  = errors.New("trace shutdown failed")
	errMetricShutdown = errors.New("metric shutdown failed")
)

type failingSpanExporter struct{ sdktrace.SpanExporter }

func (failingSpanExporter) Shutdown(context.Context) error { return errTraceShutdown }

type failingMetricExporter struct{ sdkmetric.Exporter }

func (failingMetricExporter) Shutdown(context.Context) error { return errMetricShutdown }

// failingProvider builds a Provider whose tracer and meter providers both fail on shutdown.
func failingProvider(t *testing.T) *Provider {
	t.Helper()
	spanExp, err := stdouttrace.New()
	if err != nil {
		t.Fatal(err)
	}
	metricExp, err := stdoutmetric.New()
	if err != nil {
		t.Fatal(err)
	}
	return &Provider{
		tracerProvider: sdktrace.NewTracerProvider(sdktrace.WithSyncer(failingSpanExporter{spanExp})),
		meterProvider: sdkmetric.NewMeterProvider(sdkmetric.WithReader(
			sdkmetric.NewPeriodicReader(failingMetricExporter{metricExp}),
		)),
		settings: &config.TelemetryConfig{},
	}
}

func TestExportInterval(t *testing.T) {
	got := exportInterval(&config.MetricsConfig{ExportInterval: 30})
	if got != 30*time.Second {
		t.Errorf("exportInterval = %v, want 30s", got)
	}
}

func TestProvider_AccessorsUseOwnProviders(t *testing.T) {
	tp := sdktrace.NewTracerProvider()
	mp := sdkmetric.NewMeterProvider()
	t.Cleanup(func() {
		_ = tp.Shutdown(context.Background())
		_ = mp.Shutdown(context.Background())
	})
	p := &Provider{tracerProvider: tp, meterProvider: mp, settings: &config.TelemetryConfig{}}

	if p.TracerProvider() != tp {
		t.Error("TracerProvider should return the provider's own tracer provider")
	}
	if p.MeterProvider() != mp {
		t.Error("MeterProvider should return the provider's own meter provider")
	}
	if p.Tracer("x") != tp.Tracer("x") {
		t.Error("Tracer should come from the provider's own tracer provider")
	}
	if p.Meter("x") != mp.Meter("x") {
		t.Error("Meter should come from the provider's own meter provider")
	}
}

func TestProvider_AccessorsFallBackToGlobal(t *testing.T) {
	p := &Provider{tracerProvider: nil, meterProvider: nil, settings: &config.TelemetryConfig{}}

	if p.TracerProvider() != otel.GetTracerProvider() {
		t.Error("TracerProvider should return the global tracer provider")
	}
	if p.MeterProvider() != otel.GetMeterProvider() {
		t.Error("MeterProvider should return the global meter provider")
	}
	if p.Tracer("x") != otel.Tracer("x") {
		t.Error("Tracer should come from the global tracer provider")
	}
	if p.Meter("x") != otel.Meter("x") {
		t.Error("Meter should come from the global meter provider")
	}
}

func TestProvider_ShutdownJoinsErrors(t *testing.T) {
	err := failingProvider(t).Shutdown(context.Background())
	if !errors.Is(err, errTraceShutdown) || !errors.Is(err, errMetricShutdown) {
		t.Errorf("Shutdown error = %v, want both trace and metric errors", err)
	}
}

func TestNewOtelTelemetryProvider(t *testing.T) {
	noop, err := NewOtelTelemetryProvider(context.Background(), nil)
	if err != nil || noop != (simba.NoOpTelemetryProvider{}) {
		t.Errorf("nil config: got %v, %v; want no-op provider", noop, err)
	}

	noop, err = NewOtelTelemetryProvider(context.Background(), &config.TelemetryConfig{Enabled: false})
	if err != nil || noop != (simba.NoOpTelemetryProvider{}) {
		t.Errorf("disabled config: got %v, %v; want no-op provider", noop, err)
	}

	_, err = NewOtelTelemetryProvider(context.Background(), &config.TelemetryConfig{
		Enabled: true,
		Tracing: config.TracingConfig{Enabled: true, Exporter: "invalid"},
	})
	if err == nil {
		t.Error("invalid exporter: expected error")
	}

	cfg := &config.TelemetryConfig{
		Enabled: true,
		Tracing: config.TracingConfig{Enabled: true, Exporter: "stdout", SamplingRate: 1},
	}
	prov, err := NewOtelTelemetryProvider(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	otelProv, ok := prov.(*OtelTelemetryProvider)
	if !ok {
		t.Fatalf("got %T, want *OtelTelemetryProvider", prov)
	}
	if otelProv.Provider() == nil || otelProv.telemetryConfig != cfg {
		t.Error("expected wrapped provider and config")
	}
	if err := otelProv.Shutdown(context.Background()); err != nil {
		t.Error(err)
	}
}

func TestOtelTelemetryProvider_Shutdown(t *testing.T) {
	if err := (&OtelTelemetryProvider{provider: nil, telemetryConfig: nil}).Shutdown(context.Background()); err != nil {
		t.Errorf("nil provider: got %v, want nil", err)
	}
	o := &OtelTelemetryProvider{provider: failingProvider(t), telemetryConfig: &config.TelemetryConfig{}}
	if err := o.Shutdown(context.Background()); !errors.Is(err, errTraceShutdown) {
		t.Errorf("got %v, want delegated shutdown error", err)
	}
}

type markerHandler struct{}

func (*markerHandler) ServeHTTP(http.ResponseWriter, *http.Request) {}

func middlewareCases(prov *Provider) []struct {
	name    string
	o       *OtelTelemetryProvider
	wrapped bool
} {
	enabled := func(tracing, metrics bool) *config.TelemetryConfig {
		return &config.TelemetryConfig{
			Enabled: true,
			Tracing: config.TracingConfig{Enabled: tracing},
			Metrics: config.MetricsConfig{Enabled: metrics},
		}
	}
	return []struct {
		name    string
		o       *OtelTelemetryProvider
		wrapped bool
	}{
		{"nil provider", &OtelTelemetryProvider{provider: nil, telemetryConfig: enabled(true, true)}, false},
		{"telemetry disabled", &OtelTelemetryProvider{provider: prov, telemetryConfig: &config.TelemetryConfig{
			Tracing: config.TracingConfig{Enabled: true},
			Metrics: config.MetricsConfig{Enabled: true},
		}}, false},
		{"feature disabled", &OtelTelemetryProvider{provider: prov, telemetryConfig: enabled(false, false)}, false},
		{"enabled", &OtelTelemetryProvider{provider: prov, telemetryConfig: enabled(true, true)}, true},
	}
}

func TestOtelTelemetryProvider_MiddlewareEnablement(t *testing.T) {
	prov := &Provider{
		tracerProvider: sdktrace.NewTracerProvider(),
		meterProvider:  sdkmetric.NewMeterProvider(),
		settings:       &config.TelemetryConfig{},
	}
	for _, tc := range middlewareCases(prov) {
		t.Run(tc.name, func(t *testing.T) {
			next := &markerHandler{}
			for name, mw := range map[string]func(http.Handler) http.Handler{
				"tracing": tc.o.TracingMiddleware(),
				"metrics": tc.o.MetricsMiddleware(),
			} {
				got := mw(next)
				if isNext := got == http.Handler(next); isNext == tc.wrapped {
					t.Errorf("%s: wrapped = %v, want %v", name, !isNext, tc.wrapped)
				}
			}
		})
	}
}

// responseSizeRecorded serves one request writing body and reports whether the response size metric was recorded.
func responseSizeRecorded(t *testing.T, body string) bool {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	o := &OtelTelemetryProvider{
		provider: &Provider{
			tracerProvider: nil,
			meterProvider:  sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)),
			settings:       &config.TelemetryConfig{},
		},
		telemetryConfig: &config.TelemetryConfig{Enabled: true, Metrics: config.MetricsConfig{Enabled: true}},
	}
	h := o.MetricsMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == "http.server.response.size" {
				return true
			}
		}
	}
	return false
}

func TestOtelTelemetryProvider_MetricsMiddlewareResponseSize(t *testing.T) {
	if responseSizeRecorded(t, "") {
		t.Error("empty response should not record response size")
	}
	if !responseSizeRecorded(t, "x") {
		t.Error("non-empty response should record response size")
	}
}
