package xpprovider_test

import (
	"context"
	"testing"

	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/entrepotproj/terraform-provider-entrepot/xpprovider"
)

// The exported provider is the Terraform provider: same type name and the
// same resources.
func TestNew(t *testing.T) {
	ctx := context.Background()
	p := xpprovider.New("1.2.3", "crossplane-provider-entrepot/1.2.3")

	var md fwprovider.MetadataResponse
	p.Metadata(ctx, fwprovider.MetadataRequest{}, &md)
	if md.TypeName != "entrepot" || md.Version != "1.2.3" {
		t.Fatalf("metadata: %+v", md)
	}

	names := map[string]bool{}
	for _, f := range p.Resources(ctx) {
		var rm resource.MetadataResponse
		f().Metadata(ctx, resource.MetadataRequest{ProviderTypeName: md.TypeName}, &rm)
		names[rm.TypeName] = true
	}
	for _, want := range []string{"entrepot_repository", "entrepot_blob_store", "entrepot_service_account_token"} {
		if !names[want] {
			t.Errorf("resource %s missing from %v", want, names)
		}
	}
}
