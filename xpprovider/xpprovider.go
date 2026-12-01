// Package xpprovider exposes the Entrepot provider to Go programs that run it
// in-process instead of as a Terraform plugin. The Crossplane provider for
// Entrepot (github.com/entrepotproj/crossplane-provider), generated with
// Upjet, uses it to reconcile Entrepot resources from Kubernetes. Terraform
// and OpenTofu users don't need it.
//
// The provider is built with the Terraform Plugin Framework. Its
// configuration (url, token, ca_cert_pem, insecure_skip_verify,
// timeout_seconds) and resources are the same as in Terraform.
package xpprovider

import (
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"

	"github.com/entrepotproj/terraform-provider-entrepot/internal/provider"
)

// New returns a new instance of the Entrepot provider. version is reported
// as the provider's version, and userAgent is sent with every API request
// (for example "crossplane-provider-entrepot/v0.1.0"); empty means
// "terraform-provider-entrepot/<version>".
func New(version, userAgent string) fwprovider.Provider {
	if userAgent == "" {
		return provider.New(version)()
	}
	return provider.NewWithUserAgent(version, userAgent)()
}
