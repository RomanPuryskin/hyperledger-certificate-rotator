package controllers

import (
	"context"
	"fmt"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	fabricv1 "github.com/user/fabric-cert-operator/api/v1"
	"github.com/user/fabric-cert-operator/internal/fabricca"
	"github.com/user/fabric-cert-operator/internal/metrics"
)

type CertificateRotationReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=fabric.local,resources=certificaterotations,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=fabric.local,resources=certificaterotations/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=core,resources=secrets,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;update;patch

func (r *CertificateRotationReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	start := time.Now()

	// Получаем CertificateRotation ресурс
	cr := &fabricv1.CertificateRotation{}
	if err := r.Get(ctx, req.NamespacedName, cr); err != nil {
		if errors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, fmt.Errorf("get CertificateRotation: %w", err)
	}

	targetNamespace := cr.Spec.Namespace
	if targetNamespace == "" {
		targetNamespace = cr.Namespace
	}

	renewBefore, err := time.ParseDuration(cr.Spec.RenewBefore)
	if err != nil {
		renewBefore = 24 * time.Hour
		logger.Info("Could not parse renewBefore, using 24h default")
	}

	// Читаем Secret
	secret := &corev1.Secret{}
	if err := r.Get(ctx, types.NamespacedName{
		Name:      cr.Spec.SecretName,
		Namespace: targetNamespace,
	}, secret); err != nil {
		if errors.IsNotFound(err) {
			return r.setStatus(ctx, cr, "Failed", "Secret not found", time.Minute)
		}
		return ctrl.Result{}, fmt.Errorf("get Secret: %w", err)
	}

	// Парсим сертификат
	certPEM, ok := secret.Data["tls.crt"]
	if !ok {
		return r.setStatus(ctx, cr, "Failed", "Secret missing tls.crt", 5*time.Minute)
	}
	keyPEM, ok := secret.Data["tls.key"]
	if !ok {
		return r.setStatus(ctx, cr, "Failed", "Secret missing tls.key", 5*time.Minute)
	}

	expiry, err := fabricca.ParseCertExpiry(certPEM)
	if err != nil {
		metrics.RotationFailures.WithLabelValues(cr.Name, cr.Namespace, "parse_error").Inc()
		return r.setStatus(ctx, cr, "Failed", fmt.Sprintf("Parse cert error: %v", err), 5*time.Minute)
	}

	remaining := time.Until(expiry)
	expiryDays := remaining.Hours() / 24

	logger.Info("Certificate status",
		"expiresAt", expiry.Format(time.RFC3339),
		"remaining", remaining.Round(time.Minute),
	)

	metrics.CertExpiryDays.WithLabelValues(cr.Name, cr.Namespace, cr.Spec.SecretName).Set(expiryDays)
	cr.Status.ExpiresAt = &metav1.Time{Time: expiry}

	// проверяем нужна ли ротация
	if remaining > renewBefore {
		nextCheck := remaining - renewBefore
		if nextCheck > time.Hour {
			nextCheck = time.Hour
		}
		cr.Status.Phase = "Healthy"
		cr.Status.Message = fmt.Sprintf("Valid until %s (%.1f days)", expiry.Format("2006-01-02 15:04"), expiryDays)
		_ = r.Status().Update(ctx, cr)
		metrics.ReconcileDuration.WithLabelValues(cr.Name, cr.Namespace).Observe(time.Since(start).Seconds())
		return ctrl.Result{RequeueAfter: nextCheck}, nil
	}

	// запускаем ротацию
	logger.Info("Certificate needs rotation", "remaining", remaining.Round(time.Minute))
	cr.Status.Phase = "Rotating"
	cr.Status.Message = "Rotation in progress"
	_ = r.Status().Update(ctx, cr)

	caClient := fabricca.NewClient(
		cr.Spec.FabricCA.URL,
		cr.Spec.FabricCA.User,
		cr.Spec.FabricCA.Password,
		cr.Spec.FabricCA.TLSSkipVerify,
	)

	newCertPEM, newKeyPEM, err := caClient.ReEnroll(certPEM, keyPEM)
	if err != nil {
		logger.Error(err, "ReEnroll failed")
		metrics.RotationFailures.WithLabelValues(cr.Name, cr.Namespace, "reenroll_error").Inc()
		return r.setStatus(ctx, cr, "Failed", fmt.Sprintf("ReEnroll error: %v", err), 5*time.Minute)
	}

	// обновляем Secret
	secretCopy := secret.DeepCopy()
	secretCopy.Data["tls.crt"] = newCertPEM
	secretCopy.Data["tls.key"] = newKeyPEM
	if err := r.Update(ctx, secretCopy); err != nil {
		metrics.RotationFailures.WithLabelValues(cr.Name, cr.Namespace, "secret_update_error").Inc()
		return r.setStatus(ctx, cr, "Failed", fmt.Sprintf("Secret update error: %v", err), time.Minute)
	}
	logger.Info("Secret updated", "secret", cr.Spec.SecretName)

	if cr.Spec.DeploymentName != "" {
		if err := r.restartDeployment(ctx, cr.Spec.DeploymentName, targetNamespace); err != nil {
			logger.Error(err, "Restart deployment failed (non-fatal)")
		} else {
			logger.Info("Rolling restart triggered", "deployment", cr.Spec.DeploymentName)
		}
	}

	// обновляем статус
	now := metav1.Now()
	cr.Status.LastRotationTime = &now
	cr.Status.RotationCount++
	cr.Status.Phase = "Healthy"
	cr.Status.Message = fmt.Sprintf("Rotated at %s", now.Format(time.RFC3339))
	if newExpiry, err := fabricca.ParseCertExpiry(newCertPEM); err == nil {
		cr.Status.ExpiresAt = &metav1.Time{Time: newExpiry}
	}
	_ = r.Status().Update(ctx, cr)

	metrics.RotationsTotal.WithLabelValues(cr.Name, cr.Namespace).Inc()
	metrics.ReconcileDuration.WithLabelValues(cr.Name, cr.Namespace).Observe(time.Since(start).Seconds())

	logger.Info("Rotation complete", "count", cr.Status.RotationCount)
	return ctrl.Result{RequeueAfter: time.Hour}, nil
}

func (r *CertificateRotationReconciler) restartDeployment(ctx context.Context, name, namespace string) error {
	deployment := &appsv1.Deployment{}
	if err := r.Get(ctx, types.NamespacedName{Name: name, Namespace: namespace}, deployment); err != nil {
		return fmt.Errorf("get deployment: %w", err)
	}
	copy := deployment.DeepCopy()
	if copy.Spec.Template.Annotations == nil {
		copy.Spec.Template.Annotations = make(map[string]string)
	}
	// Изменение аннотации триггерит rolling update
	copy.Spec.Template.Annotations["fabric.local/cert-rotated-at"] = time.Now().Format(time.RFC3339)
	return r.Update(ctx, copy)
}

func (r *CertificateRotationReconciler) setStatus(
	ctx context.Context, cr *fabricv1.CertificateRotation,
	phase, message string, requeue time.Duration,
) (ctrl.Result, error) {
	cr.Status.Phase = phase
	cr.Status.Message = message
	_ = r.Status().Update(ctx, cr)
	return ctrl.Result{RequeueAfter: requeue}, nil
}

func (r *CertificateRotationReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&fabricv1.CertificateRotation{}).
		Complete(r)
}
