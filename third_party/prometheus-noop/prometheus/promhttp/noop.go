// Package promhttp is Daal's no-op stand-in for
// github.com/prometheus/client_golang/prometheus/promhttp: the two
// round-tripper wrappers hcloud-go names, each returning the transport
// it is given, unchanged. See ../../README.md.
package promhttp

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
)

// RoundTripperFunc adapts a function to http.RoundTripper.
type RoundTripperFunc func(*http.Request) (*http.Response, error)

// RoundTrip calls f.
func (f RoundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// InstrumentRoundTripperInFlight returns next unchanged.
func InstrumentRoundTripperInFlight(_ prometheus.Gauge, next http.RoundTripper) RoundTripperFunc {
	return next.RoundTrip
}

// InstrumentRoundTripperDuration returns next unchanged.
func InstrumentRoundTripperDuration(_ *prometheus.HistogramVec, next http.RoundTripper) RoundTripperFunc {
	return next.RoundTrip
}
