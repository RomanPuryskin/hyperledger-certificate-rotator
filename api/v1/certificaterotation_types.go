package v1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// параметры подключения к Fabric CA
type FabricCAConfig struct {
	URL           string `json:"url"`
	User          string `json:"user"`
	Password      string `json:"password"`
	TLSSkipVerify bool   `json:"tlsSkipVerify,omitempty"`
}

// желаемое состояние
type CertificateRotationSpec struct {
	SecretName     string         `json:"secretName"`
	RenewBefore    string         `json:"renewBefore,omitempty"`
	FabricCA       FabricCAConfig `json:"fabricCA"`
	DeploymentName string         `json:"deploymentName,omitempty"`
	Namespace      string         `json:"namespace,omitempty"`
}

// наблюдаемое состояние
type CertificateRotationStatus struct {
	LastRotationTime *metav1.Time `json:"lastRotationTime,omitempty"`
	ExpiresAt        *metav1.Time `json:"expiresAt,omitempty"`
	Phase            string       `json:"phase,omitempty"`
	Message          string       `json:"message,omitempty"`
	RotationCount    int64        `json:"rotationCount,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="ExpiresAt",type=string,JSONPath=`.status.expiresAt`
// +kubebuilder:printcolumn:name="Rotations",type=integer,JSONPath=`.status.rotationCount`

type CertificateRotation struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              CertificateRotationSpec   `json:"spec,omitempty"`
	Status            CertificateRotationStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

type CertificateRotationList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []CertificateRotation `json:"items"`
}

func init() {
	SchemeBuilder.Register(&CertificateRotation{}, &CertificateRotationList{})
}
