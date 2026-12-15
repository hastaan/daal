// Package prometheus is Daal's no-op stand-in for
// github.com/prometheus/client_golang/prometheus, used ONLY by the
// publisher helper (cmd/daal-deploy, shipped as libdaal_deploy.so).
//
// hcloud-go imports the real client for one optional feature,
// hcloud.WithInstrumentation, which Daal never calls. The real client
// pulls in protobuf, procfs and client_model: about 0.7 MB of every APK
// download and 2.5 MB on the phone, for metrics nobody records. This
// package carries exactly the API surface hcloud-go names, and every
// call does nothing.
//
// If an hcloud-go update needs more of the API, the helper build fails
// loudly (a missing name), never silently. See ../README.md.
package prometheus

// Collector is anything a Registerer accepts.
type Collector interface{ daalNoopCollector() }

// Registerer is the registry hcloud.WithInstrumentation would take.
// Nothing in this module implements it, so nothing can be registered.
type Registerer interface {
	Register(Collector) error
	MustRegister(...Collector)
	Unregister(Collector) bool
}

// AlreadyRegisteredError mirrors the real type's shape.
type AlreadyRegisteredError struct {
	ExistingCollector, NewCollector Collector
}

func (AlreadyRegisteredError) Error() string {
	return "duplicate metrics collector registration attempted"
}

// GaugeOpts, CounterOpts and HistogramOpts carry the fields hcloud-go sets.
type GaugeOpts struct {
	Namespace, Subsystem, Name, Help string
	ConstLabels                      map[string]string
}

type CounterOpts GaugeOpts

type HistogramOpts struct {
	Namespace, Subsystem, Name, Help string
	ConstLabels                      map[string]string
	Buckets                          []float64
}

// DefBuckets matches the real default buckets.
var DefBuckets = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10}

// Gauge records nothing.
type Gauge interface {
	Collector
	Inc()
	Dec()
	Set(float64)
}

type gauge struct{}

func (gauge) daalNoopCollector() {}
func (gauge) Inc()               {}
func (gauge) Dec()               {}
func (gauge) Set(float64)        {}

// NewGauge returns a gauge that records nothing.
func NewGauge(GaugeOpts) Gauge { return gauge{} }

// Counter records nothing.
type Counter interface {
	Inc()
	Add(float64)
}

type counter struct{}

func (counter) Inc()        {}
func (counter) Add(float64) {}

// CounterVec hands out counters that record nothing.
type CounterVec struct{}

func (*CounterVec) daalNoopCollector()                {}
func (*CounterVec) WithLabelValues(...string) Counter { return counter{} }

// NewCounterVec returns a CounterVec that records nothing.
func NewCounterVec(CounterOpts, []string) *CounterVec { return &CounterVec{} }

// Observer records nothing.
type Observer interface{ Observe(float64) }

type observer struct{}

func (observer) Observe(float64) {}

// HistogramVec hands out observers that record nothing.
type HistogramVec struct{}

func (*HistogramVec) daalNoopCollector()                 {}
func (*HistogramVec) WithLabelValues(...string) Observer { return observer{} }

// NewHistogramVec returns a HistogramVec that records nothing.
func NewHistogramVec(HistogramOpts, []string) *HistogramVec { return &HistogramVec{} }
