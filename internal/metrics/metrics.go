package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

var (
	CertExpiryDays = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "fabric_cert_expiry_days",
		Help: "Days until certificate expiration",
	}, []string{"name", "namespace", "secret"})

	RotationsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "fabric_cert_rotations_total",
		Help: "Total successful certificate rotations",
	}, []string{"name", "namespace"})

	RotationFailures = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "fabric_cert_rotation_failures_total",
		Help: "Total failed rotation attempts",
	}, []string{"name", "namespace", "reason"})

	ReconcileDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "fabric_cert_reconcile_duration_seconds",
		Help:    "Duration of reconcile loop",
		Buckets: prometheus.DefBuckets,
	}, []string{"name", "namespace"})
)

func init() {
	metrics.Registry.MustRegister(
		CertExpiryDays,
		RotationsTotal,
		RotationFailures,
		ReconcileDuration,
	)
}
