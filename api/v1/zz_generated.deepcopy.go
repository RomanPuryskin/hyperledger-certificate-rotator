package v1

import runtime "k8s.io/apimachinery/pkg/runtime"

func (in *CertificateRotation) DeepCopyInto(out *CertificateRotation) {
	*out = *in
	out.TypeMeta = in.TypeMeta
	in.ObjectMeta.DeepCopyInto(&out.ObjectMeta)
	out.Spec = in.Spec
	in.Status.DeepCopyInto(&out.Status)
}

func (in *CertificateRotation) DeepCopy() *CertificateRotation {
	if in == nil {
		return nil
	}
	out := new(CertificateRotation)
	in.DeepCopyInto(out)
	return out
}

func (in *CertificateRotation) DeepCopyObject() runtime.Object {
	if c := in.DeepCopy(); c != nil {
		return c
	}
	return nil
}

func (in *CertificateRotationList) DeepCopyInto(out *CertificateRotationList) {
	*out = *in
	out.TypeMeta = in.TypeMeta
	in.ListMeta.DeepCopyInto(&out.ListMeta)
	if in.Items != nil {
		in, out := &in.Items, &out.Items
		*out = make([]CertificateRotation, len(*in))
		for i := range *in {
			(*in)[i].DeepCopyInto(&(*out)[i])
		}
	}
}

func (in *CertificateRotationList) DeepCopy() *CertificateRotationList {
	if in == nil {
		return nil
	}
	out := new(CertificateRotationList)
	in.DeepCopyInto(out)
	return out
}

func (in *CertificateRotationList) DeepCopyObject() runtime.Object {
	if c := in.DeepCopy(); c != nil {
		return c
	}
	return nil
}

func (in *CertificateRotationSpec) DeepCopyInto(out *CertificateRotationSpec) {
	*out = *in
	out.FabricCA = in.FabricCA
}

func (in *CertificateRotationSpec) DeepCopy() *CertificateRotationSpec {
	if in == nil {
		return nil
	}
	out := new(CertificateRotationSpec)
	in.DeepCopyInto(out)
	return out
}

func (in *CertificateRotationStatus) DeepCopyInto(out *CertificateRotationStatus) {
	*out = *in
	if in.LastRotationTime != nil {
		in, out := &in.LastRotationTime, &out.LastRotationTime
		*out = (*in).DeepCopy()
	}
	if in.ExpiresAt != nil {
		in, out := &in.ExpiresAt, &out.ExpiresAt
		*out = (*in).DeepCopy()
	}
}

func (in *CertificateRotationStatus) DeepCopy() *CertificateRotationStatus {
	if in == nil {
		return nil
	}
	out := new(CertificateRotationStatus)
	in.DeepCopyInto(out)
	return out
}

func (in *FabricCAConfig) DeepCopyInto(out *FabricCAConfig) { *out = *in }

func (in *FabricCAConfig) DeepCopy() *FabricCAConfig {
	if in == nil {
		return nil
	}
	out := new(FabricCAConfig)
	in.DeepCopyInto(out)
	return out
}
