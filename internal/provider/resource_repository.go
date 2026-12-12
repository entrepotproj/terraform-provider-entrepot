package provider

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/entrepotproj/terraform-provider-entrepot/internal/client"
)

func init() { registerResource(NewRepositoryResource) }

var (
	_ resource.Resource                   = (*repositoryResource)(nil)
	_ resource.ResourceWithImportState    = (*repositoryResource)(nil)
	_ resource.ResourceWithValidateConfig = (*repositoryResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*repositoryResource)(nil)
)

func NewRepositoryResource() resource.Resource { return &repositoryResource{} }

type repositoryResource struct{ resourceBase }

var repositoryFormats = []string{"raw", "pypi", "npm", "docker", "apt", "yum", "helm"}

type repositoryModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Format          types.String `tfsdk:"format"`
	Kind            types.String `tfsdk:"kind"`
	BlobStore       types.String `tfsdk:"blob_store"`
	Description     types.String `tfsdk:"description"`
	Online          types.Bool   `tfsdk:"online"`
	AnonymousRead   types.Bool   `tfsdk:"anonymous_read"`
	Proxy           types.Object `tfsdk:"proxy"`
	Hosted          types.Object `tfsdk:"hosted"`
	Group           types.Object `tfsdk:"group"`
	Scan            types.Object `tfsdk:"scan"`
	CleanupPolicies types.List   `tfsdk:"cleanup_policies"`
	Docker          types.Object `tfsdk:"docker"`
	URL             types.String `tfsdk:"url"`
}

type dockerModel struct {
	Host types.String `tfsdk:"host"`
}

var dockerAttrTypes = map[string]attr.Type{"host": types.StringType}

type proxyModel struct {
	RemoteURL               types.String `tfsdk:"remote_url"`
	Username                types.String `tfsdk:"username"`
	Password                types.String `tfsdk:"password"`
	MetadataTTLSeconds      types.Int64  `tfsdk:"metadata_ttl_seconds"`
	ContentTTLSeconds       types.Int64  `tfsdk:"content_ttl_seconds"`
	NegativeCacheTTLSeconds types.Int64  `tfsdk:"negative_cache_ttl_seconds"`
	RoutingRule             types.String `tfsdk:"routing_rule"`
}

type hostedModel struct {
	AllowRedeploy types.Bool   `tfsdk:"allow_redeploy"`
	Apt           types.Object `tfsdk:"apt"`
	Yum           types.Object `tfsdk:"yum"`
}

type aptModel struct {
	Distributions types.List `tfsdk:"distributions"`
}

type aptDistributionModel struct {
	Name          types.String `tfsdk:"name"`
	Components    types.List   `tfsdk:"components"`
	Architectures types.List   `tfsdk:"architectures"`
	Origin        types.String `tfsdk:"origin"`
	Label         types.String `tfsdk:"label"`
}

type yumModel struct {
	RepodataDepth types.Int64 `tfsdk:"repodata_depth"`
}

type groupModel struct {
	Members      types.List `tfsdk:"members"`
	PreferHosted types.Bool `tfsdk:"prefer_hosted"`
}

type scanModel struct {
	Scanners           types.List   `tfsdk:"scanners"`
	Mode               types.String `tfsdk:"mode"`
	SeverityThreshold  types.String `tfsdk:"severity_threshold"`
	OnUpload           types.Bool   `tfsdk:"on_upload"`
	OnProxyFetch       types.Bool   `tfsdk:"on_proxy_fetch"`
	BlockUntilScanned  types.Bool   `tfsdk:"block_until_scanned"`
	HoldSeconds        types.Int64  `tfsdk:"hold_seconds"`
	BlockOnError       types.Bool   `tfsdk:"block_on_error"`
	BackgroundScanners types.List   `tfsdk:"background_scanners"`
	Distro             types.String `tfsdk:"distro"`
}

var (
	proxyAttrTypes = map[string]attr.Type{
		"remote_url": types.StringType, "username": types.StringType, "password": types.StringType,
		"metadata_ttl_seconds": types.Int64Type, "content_ttl_seconds": types.Int64Type,
		"negative_cache_ttl_seconds": types.Int64Type, "routing_rule": types.StringType,
	}
	aptDistributionAttrTypes = map[string]attr.Type{
		"name": types.StringType, "components": types.ListType{ElemType: types.StringType},
		"architectures": types.ListType{ElemType: types.StringType}, "origin": types.StringType, "label": types.StringType,
	}
	aptAttrTypes = map[string]attr.Type{
		"distributions": types.ListType{ElemType: types.ObjectType{AttrTypes: aptDistributionAttrTypes}},
	}
	yumAttrTypes    = map[string]attr.Type{"repodata_depth": types.Int64Type}
	hostedAttrTypes = map[string]attr.Type{
		"allow_redeploy": types.BoolType,
		"apt":            types.ObjectType{AttrTypes: aptAttrTypes},
		"yum":            types.ObjectType{AttrTypes: yumAttrTypes},
	}
	groupAttrTypes = map[string]attr.Type{"members": types.ListType{ElemType: types.StringType}, "prefer_hosted": types.BoolType}
	scanAttrTypes  = map[string]attr.Type{
		"scanners": types.ListType{ElemType: types.StringType}, "mode": types.StringType,
		"severity_threshold": types.StringType, "on_upload": types.BoolType, "on_proxy_fetch": types.BoolType,
		"block_until_scanned": types.BoolType, "hold_seconds": types.Int64Type, "block_on_error": types.BoolType,
		"background_scanners": types.ListType{ElemType: types.StringType}, "distro": types.StringType,
	}
)

func (r *repositoryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_repository"
}

func (r *repositoryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	stringList := func(desc string, optionalComputed bool) schema.ListAttribute {
		a := schema.ListAttribute{ElementType: types.StringType, Optional: true, MarkdownDescription: desc}
		a.Computed = optionalComputed
		return a
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A repository: `hosted` (you publish to it), `proxy` (pull-through cache of an upstream) " +
			"or `group` (an ordered union of repositories of the same format).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, MarkdownDescription: "Same as `name`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name": schema.StringAttribute{Required: true, Validators: nameValidators(), PlanModifiers: replace,
				MarkdownDescription: "Repository name (part of client URLs). Changing it forces a new repository."},
			"format": schema.StringAttribute{Required: true, PlanModifiers: replace,
				Validators:          []validator.String{stringvalidator.OneOf(repositoryFormats...)},
				MarkdownDescription: "One of `raw`, `pypi`, `npm`, `docker`, `apt`, `yum`, `helm`. Changing it forces a new repository."},
			"kind": schema.StringAttribute{Required: true, PlanModifiers: replace,
				Validators:          []validator.String{stringvalidator.OneOf("hosted", "proxy", "group")},
				MarkdownDescription: "`hosted`, `proxy` or `group`. Changing it forces a new repository."},
			"blob_store": schema.StringAttribute{Required: true, PlanModifiers: replace,
				MarkdownDescription: "Blob store for the repository's content. Changing it forces a new repository (content is not migrated)."},
			"description": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("")},
			"online": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Offline proxies serve only cached content."},
			"anonymous_read": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				MarkdownDescription: "Allow unauthenticated reads."},
			"url": schema.StringAttribute{Computed: true, MarkdownDescription: "URL to configure package clients with.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"proxy": schema.SingleNestedAttribute{
				Optional: true, MarkdownDescription: "Required for `kind = \"proxy\"`.",
				Attributes: map[string]schema.Attribute{
					"remote_url": schema.StringAttribute{Required: true, MarkdownDescription: "Upstream URL, e.g. `https://registry.npmjs.org`."},
					"username":   schema.StringAttribute{Optional: true},
					"password": schema.StringAttribute{Optional: true, Sensitive: true,
						MarkdownDescription: "Write-only: never returned by the API, so changes made outside Terraform are not detected."},
					"metadata_ttl_seconds":       schema.Int64Attribute{Optional: true, MarkdownDescription: "Cache time for indexes/metadata (server default 3600)."},
					"content_ttl_seconds":        schema.Int64Attribute{Optional: true, MarkdownDescription: "Cache time for artifacts (default: never expire)."},
					"negative_cache_ttl_seconds": schema.Int64Attribute{Optional: true, MarkdownDescription: "Cache time for upstream 404s (server default 300, -1 disables)."},
					"routing_rule":               schema.StringAttribute{Optional: true, MarkdownDescription: "Name of an `entrepot_routing_rule` restricting what is fetched upstream."},
				},
			},
			"hosted": schema.SingleNestedAttribute{
				Optional: true, Computed: true, MarkdownDescription: "Settings for `kind = \"hosted\"`.",
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
				Attributes: map[string]schema.Attribute{
					"allow_redeploy": schema.BoolAttribute{Optional: true, Computed: true,
						MarkdownDescription: "Allow overwriting existing versions (for Docker: moving tags). Server default: false, true for Docker."},
					"apt": schema.SingleNestedAttribute{Optional: true, MarkdownDescription: "Apt distributions to publish.",
						Attributes: map[string]schema.Attribute{
							"distributions": schema.ListNestedAttribute{Optional: true,
								NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
									"name":          schema.StringAttribute{Required: true, MarkdownDescription: "e.g. `stable`, `bookworm`."},
									"components":    stringList("Components (default `main`).", true),
									"architectures": stringList("Architectures, e.g. `amd64`, `arm64`, `all`.", true),
									"origin":        schema.StringAttribute{Optional: true},
									"label":         schema.StringAttribute{Optional: true},
								}},
							},
						},
					},
					"yum": schema.SingleNestedAttribute{Optional: true, MarkdownDescription: "Yum repodata settings.",
						Attributes: map[string]schema.Attribute{
							"repodata_depth": schema.Int64Attribute{Optional: true, Computed: true,
								Validators:          []validator.Int64{int64validator.Between(0, 5)},
								MarkdownDescription: "Directory depth at which repodata is generated (0 = root)."},
						},
					},
				},
			},
			"group": schema.SingleNestedAttribute{
				Optional: true, MarkdownDescription: "Required for `kind = \"group\"`.",
				Attributes: map[string]schema.Attribute{
					"members": schema.ListAttribute{ElementType: types.StringType, Required: true,
						Validators:          []validator.List{listvalidator.SizeAtLeast(1)},
						MarkdownDescription: "Member repositories, searched in order."},
					"prefer_hosted": schema.BoolAttribute{Optional: true, Computed: true,
						MarkdownDescription: "npm/PyPI/Helm: never serve a package name from proxy members when a hosted member has it (dependency-confusion protection). Server default: true."},
				},
			},
			"scan": schema.SingleNestedAttribute{
				Optional: true, MarkdownDescription: "Vulnerability scanning policy.",
				Attributes: map[string]schema.Attribute{
					"scanners": schema.ListAttribute{ElementType: types.StringType, Optional: true, Computed: true,
						MarkdownDescription: "Names of `entrepot_scanner`s to run."},
					"mode": schema.StringAttribute{Optional: true, Computed: true,
						Validators:          []validator.String{stringvalidator.OneOf("off", "warn", "quarantine")},
						MarkdownDescription: "`off`, `warn` (record findings) or `quarantine` (block downloads). Server default: warn."},
					"severity_threshold": schema.StringAttribute{Optional: true, Computed: true,
						Validators:          []validator.String{stringvalidator.OneOf("critical", "high", "medium", "low")},
						MarkdownDescription: "Lowest severity that quarantines. Server default: high."},
					"on_upload":      schema.BoolAttribute{Optional: true, Computed: true},
					"on_proxy_fetch": schema.BoolAttribute{Optional: true, Computed: true},
					"block_until_scanned": schema.BoolAttribute{Optional: true, Computed: true,
						MarkdownDescription: "Quarantine mode: block downloads of components that have not been scanned yet. Server default: false."},
					"hold_seconds": schema.Int64Attribute{Optional: true, Computed: true,
						Validators: []validator.Int64{int64validator.Between(0, 600)},
						MarkdownDescription: "Quarantine mode with `block_until_scanned`: keep a download of content that is still being " +
							"scanned open for up to this many seconds, waiting for the verdict, instead of refusing it at once. When the " +
							"hold runs out the client gets `503` with `Retry-After`. Server default: 0 (no hold). Requires Entrepot 1.2.0 or later."},
					"block_on_error": schema.BoolAttribute{Optional: true, Computed: true,
						MarkdownDescription: "Quarantine mode: fail closed, blocking downloads of components whose latest scan failed until " +
							"a retry succeeds. Verdicts become strict: a component stays pending until every selected scanner has scanned " +
							"its current content. Server default: false. Requires Entrepot 1.2.0 or later."},
					"background_scanners": schema.ListAttribute{ElementType: types.StringType, Optional: true, Computed: true,
						MarkdownDescription: "Scanners (from `scanners`) that run in the background: `block_until_scanned` and " +
							"`hold_seconds` don't wait for them and `block_on_error` ignores their errors. Their findings still " +
							"quarantine the component once they finish, so later downloads are blocked. For slow scanners such as " +
							"MetaDefender on large images. Server default: none. Requires Entrepot 1.7.0 or later."},
					"distro": schema.StringAttribute{Optional: true,
						MarkdownDescription: "Apt/Yum: distribution for vulnerability matching, e.g. `debian-12`, `rocky-9`."},
				},
			},
			"cleanup_policies": schema.ListAttribute{ElementType: types.StringType, Optional: true,
				Validators:          []validator.List{listvalidator.SizeAtLeast(1)},
				MarkdownDescription: "Names of `entrepot_cleanup_policy`s applied to the repository."},
			"docker": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Docker repositories only. Requires Entrepot 1.3.1 or later.",
				Attributes: map[string]schema.Attribute{
					"host": schema.StringAttribute{Required: true,
						Validators: []validator.String{stringvalidator.RegexMatches(dockerHostRE,
							"must be a hostname such as hub.entrepot.example.com, without scheme, port or path")},
						MarkdownDescription: "Hostname on which the registry API is this repository, e.g. `hub.entrepot.example.com`: " +
							"images become `host/image` instead of `entrepot-host/repository/image`, and a Docker Hub proxy can be " +
							"Docker Engine's `registry-mirrors` entry. Point DNS and TLS for it at Entrepot. Unique across repositories, " +
							"and not the server's own host. The path form keeps working."},
				},
			},
		},
	}
}

// dockerHostRE loosely matches a hostname (the server validates it fully).
var dockerHostRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?\.?$`)

// ModifyPlan marks url unknown when docker.host changes: url is the
// repository's hostname when it has one, and is otherwise kept from state.
func (r *repositoryResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state repositoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	host := func(o types.Object) string {
		var d dockerModel
		if objectAs(ctx, o, &d, &resp.Diagnostics) && !d.Host.IsUnknown() {
			return strings.ToLower(strings.TrimSuffix(d.Host.ValueString(), "."))
		}
		if o.IsUnknown() {
			return "\x00unknown"
		}
		return ""
	}
	if host(plan.Docker) != host(state.Docker) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("url"), types.StringUnknown())...)
	}
}

func (r *repositoryResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m repositoryModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.Kind.IsUnknown() {
		return
	}
	kind := m.Kind.ValueString()
	if kind == "proxy" && m.Proxy.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("proxy"), "Missing proxy settings", `kind = "proxy" requires proxy`)
	}
	if kind == "group" && m.Group.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("group"), "Missing group settings", `kind = "group" requires group`)
	}
	if kind != "proxy" && !m.Proxy.IsNull() && !m.Proxy.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("proxy"), "Unexpected proxy settings", "proxy is only valid for kind = \"proxy\"")
	}
	if kind != "group" && !m.Group.IsNull() && !m.Group.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("group"), "Unexpected group settings", "group is only valid for kind = \"group\"")
	}
	if kind != "hosted" && !m.Hosted.IsNull() && !m.Hosted.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("hosted"), "Unexpected hosted settings", "hosted is only valid for kind = \"hosted\"")
	}
	if !m.Docker.IsNull() && !m.Docker.IsUnknown() && !m.Format.IsUnknown() && m.Format.ValueString() != "docker" {
		resp.Diagnostics.AddAttributeError(path.Root("docker"), "Unexpected docker settings",
			"docker is only valid for format = \"docker\"")
	}
	var s scanModel
	if objectAs(ctx, m.Scan, &s, &resp.Diagnostics) && !s.BackgroundScanners.IsNull() && !s.BackgroundScanners.IsUnknown() &&
		!s.Scanners.IsUnknown() && !hasUnknownElement(s.BackgroundScanners) && !hasUnknownElement(s.Scanners) {
		scanners := stringList(ctx, s.Scanners, &resp.Diagnostics)
		for _, name := range stringList(ctx, s.BackgroundScanners, &resp.Diagnostics) {
			if !slices.Contains(scanners, name) {
				resp.Diagnostics.AddAttributeError(path.Root("scan").AtName("background_scanners"), "Unknown background scanner",
					fmt.Sprintf("%q is not one of scan.scanners", name))
			}
		}
	}
	if objectAs(ctx, m.Scan, &s, &resp.Diagnostics) && !s.HoldSeconds.IsNull() && !s.HoldSeconds.IsUnknown() && s.HoldSeconds.ValueInt64() > 0 {
		quarantine := !s.Mode.IsNull() && !s.Mode.IsUnknown() && s.Mode.ValueString() == "quarantine"
		blocks := !s.BlockUntilScanned.IsNull() && !s.BlockUntilScanned.IsUnknown() && s.BlockUntilScanned.ValueBool()
		if (!s.Mode.IsUnknown() && !quarantine) || (!s.BlockUntilScanned.IsUnknown() && !blocks) {
			resp.Diagnostics.AddAttributeWarning(path.Root("scan").AtName("hold_seconds"), "hold_seconds has no effect",
				`hold_seconds only applies with mode = "quarantine" and block_until_scanned = true`)
		}
	}
}

func (r *repositoryResource) input(ctx context.Context, m *repositoryModel, diags *diag.Diagnostics) client.RepositoryInput {
	in := client.RepositoryInput{
		Name: m.Name.ValueString(), Format: client.RepositoryInputFormat(m.Format.ValueString()),
		Kind: client.RepositoryKind(m.Kind.ValueString()), BlobStore: m.BlobStore.ValueString(),
		Description: strPtr(m.Description), Online: boolPtr(m.Online), AnonymousRead: boolPtr(m.AnonymousRead),
	}
	var p proxyModel
	if objectAs(ctx, m.Proxy, &p, diags) {
		in.Proxy = &client.ProxySettings{
			RemoteUrl: p.RemoteURL.ValueString(), Username: strPtr(p.Username), Password: strPtr(p.Password),
			MetadataTtlSeconds: intPtr(p.MetadataTTLSeconds), ContentTtlSeconds: intPtr(p.ContentTTLSeconds),
			NegativeCacheTtlSeconds: intPtr(p.NegativeCacheTTLSeconds), RoutingRule: strPtr(p.RoutingRule),
		}
	}
	var h hostedModel
	if objectAs(ctx, m.Hosted, &h, diags) {
		hs := &client.HostedSettings{AllowRedeploy: boolPtr(h.AllowRedeploy)}
		var a aptModel
		if objectAs(ctx, h.Apt, &a, diags) {
			var dists []aptDistributionModel
			if !a.Distributions.IsNull() && !a.Distributions.IsUnknown() {
				diags.Append(a.Distributions.ElementsAs(ctx, &dists, false)...)
			}
			out := []client.AptDistribution{}
			for _, d := range dists {
				ad := client.AptDistribution{Name: d.Name.ValueString(), Origin: strPtr(d.Origin), Label: strPtr(d.Label)}
				if c := stringList(ctx, d.Components, diags); c != nil {
					ad.Components = &c
				}
				if c := stringList(ctx, d.Architectures, diags); c != nil {
					ad.Architectures = &c
				}
				out = append(out, ad)
			}
			hs.Apt = &client.AptHostedSettings{Distributions: &out}
		}
		var y yumModel
		if objectAs(ctx, h.Yum, &y, diags) {
			hs.Yum = &client.YumHostedSettings{RepodataDepth: intPtr(y.RepodataDepth)}
		}
		in.Hosted = hs
	}
	var g groupModel
	if objectAs(ctx, m.Group, &g, diags) {
		in.Group = &client.GroupSettings{Members: stringList(ctx, g.Members, diags), PreferHosted: boolPtr(g.PreferHosted)}
	}
	var s scanModel
	if objectAs(ctx, m.Scan, &s, diags) {
		ss := &client.ScanSettings{
			OnUpload: boolPtr(s.OnUpload), OnProxyFetch: boolPtr(s.OnProxyFetch),
			BlockUntilScanned: boolPtr(s.BlockUntilScanned), Distro: strPtr(s.Distro),
			HoldSeconds: intPtr(s.HoldSeconds), BlockOnError: boolPtr(s.BlockOnError),
		}
		if l := stringList(ctx, s.Scanners, diags); l != nil {
			ss.Scanners = &l
		}
		// Only sent when set, so servers without the setting keep accepting
		// the request; leaving it out clears it.
		if l := stringList(ctx, s.BackgroundScanners, diags); len(l) > 0 {
			ss.BackgroundScanners = &l
		}
		if v := strPtr(s.Mode); v != nil {
			ss.Mode = ptr(client.ScanSettingsMode(*v))
		}
		if v := strPtr(s.SeverityThreshold); v != nil {
			ss.SeverityThreshold = ptr(client.ScanSettingsSeverityThreshold(*v))
		}
		in.Scan = ss
	}
	if l := stringList(ctx, m.CleanupPolicies, diags); l != nil {
		in.Cleanup = &client.CleanupSettings{Policies: &l}
	}
	// Only sent when set, so servers without the setting keep accepting the
	// request; leaving it out removes the hostname.
	var d dockerModel
	if objectAs(ctx, m.Docker, &d, diags) && !d.Host.IsNull() {
		in.Docker = &client.DockerSettings{Host: strPtr(d.Host)}
	}
	return in
}

func (r *repositoryResource) fromAPI(ctx context.Context, rp *client.Repository, m *repositoryModel, diags *diag.Diagnostics) {
	m.ID = types.StringValue(rp.Name)
	m.Name = types.StringValue(rp.Name)
	m.Format = types.StringValue(rp.Format)
	m.Kind = types.StringValue(string(rp.Kind))
	m.BlobStore = types.StringValue(rp.BlobStore)
	m.Description = types.StringValue(rp.Description)
	m.Online = types.BoolValue(rp.Online)
	m.AnonymousRead = types.BoolValue(rp.AnonymousRead)
	m.URL = types.StringValue(rp.Url)

	// Proxy: keep the write-only password from prior state/plan.
	var oldProxy proxyModel
	password := types.StringNull()
	if objectAs(ctx, m.Proxy, &oldProxy, diags) {
		password = oldProxy.Password
	}
	m.Proxy = types.ObjectNull(proxyAttrTypes)
	if p := rp.Proxy; p != nil {
		// The server drops trailing slashes from the remote URL; keep the
		// configured spelling.
		remoteURL := sameSpelling(oldProxy.RemoteURL, types.StringValue(p.RemoteUrl),
			func(s string) string { return strings.TrimRight(s, "/") })
		m.Proxy = objectFrom(ctx, proxyAttrTypes, proxyModel{
			RemoteURL: remoteURL, Username: strValOrEmpty(p.Username), Password: password,
			MetadataTTLSeconds: intValNonZero(p.MetadataTtlSeconds), ContentTTLSeconds: intValNonZero(p.ContentTtlSeconds),
			NegativeCacheTTLSeconds: intValNonZero(p.NegativeCacheTtlSeconds), RoutingRule: strValOrEmpty(p.RoutingRule),
		}, diags)
	}

	m.Hosted = types.ObjectNull(hostedAttrTypes)
	if h := rp.Hosted; h != nil {
		hm := hostedModel{
			AllowRedeploy: types.BoolValue(deref(h.AllowRedeploy)),
			Apt:           types.ObjectNull(aptAttrTypes),
			Yum:           types.ObjectNull(yumAttrTypes),
		}
		if h.Apt != nil {
			var dists []aptDistributionModel
			for _, d := range deref(h.Apt.Distributions) {
				dists = append(dists, aptDistributionModel{
					Name: types.StringValue(d.Name), Components: listValue(deref(d.Components), false),
					Architectures: listValue(deref(d.Architectures), false),
					Origin:        strValOrEmpty(d.Origin), Label: strValOrEmpty(d.Label),
				})
			}
			distList, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: aptDistributionAttrTypes}, dists)
			diags.Append(d...)
			if len(dists) == 0 {
				distList = types.ListNull(types.ObjectType{AttrTypes: aptDistributionAttrTypes})
			}
			hm.Apt = objectFrom(ctx, aptAttrTypes, aptModel{Distributions: distList}, diags)
		}
		if h.Yum != nil {
			hm.Yum = objectFrom(ctx, yumAttrTypes, yumModel{RepodataDepth: intVal(h.Yum.RepodataDepth)}, diags)
		}
		m.Hosted = objectFrom(ctx, hostedAttrTypes, hm, diags)
	}

	m.Group = types.ObjectNull(groupAttrTypes)
	if g := rp.Group; g != nil {
		m.Group = objectFrom(ctx, groupAttrTypes, groupModel{
			Members: listValue(g.Members, false), PreferHosted: types.BoolValue(g.PreferHosted == nil || *g.PreferHosted),
		}, diags)
	}

	m.Scan = types.ObjectNull(scanAttrTypes)
	if s := rp.Scan; s != nil {
		sm := scanModel{
			Scanners:          listValue(deref(s.Scanners), false),
			Mode:              types.StringValue("warn"),
			SeverityThreshold: types.StringValue("high"),
			OnUpload:          types.BoolValue(s.OnUpload == nil || *s.OnUpload),
			OnProxyFetch:      types.BoolValue(s.OnProxyFetch == nil || *s.OnProxyFetch),
			BlockUntilScanned: types.BoolValue(deref(s.BlockUntilScanned)),
			HoldSeconds:       types.Int64Value(int64(deref(s.HoldSeconds))),
			BlockOnError:      types.BoolValue(deref(s.BlockOnError)),
			// Servers before 1.7.0 omit it: none.
			BackgroundScanners: listValue(deref(s.BackgroundScanners), false),
			Distro:             strValOrEmpty(s.Distro),
		}
		if s.Mode != nil {
			sm.Mode = types.StringValue(string(*s.Mode))
		}
		if s.SeverityThreshold != nil {
			sm.SeverityThreshold = types.StringValue(string(*s.SeverityThreshold))
		}
		m.Scan = objectFrom(ctx, scanAttrTypes, sm, diags)
	}

	m.CleanupPolicies = types.ListNull(types.StringType)
	if c := rp.Cleanup; c != nil && len(deref(c.Policies)) > 0 {
		m.CleanupPolicies = listValue(deref(c.Policies), true)
	}

	var oldD dockerModel
	hadD := objectAs(ctx, m.Docker, &oldD, diags)
	m.Docker = types.ObjectNull(dockerAttrTypes)
	if d := rp.Docker; d != nil && deref(d.Host) != "" {
		host := types.StringValue(*d.Host)
		// The server lowercases the hostname (and drops a final dot): keep
		// the configured spelling.
		if hadD {
			norm := func(s string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".")) }
			host = sameSpelling(oldD.Host, host, norm)
		}
		m.Docker = objectFrom(ctx, dockerAttrTypes, dockerModel{Host: host}, diags)
	}
}

func (r *repositoryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan repositoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	in := r.input(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	res, err := r.api.CreateRepositoryWithResponse(ctx, in)
	if err = check(res, err, http.StatusCreated); err != nil {
		apiError(&resp.Diagnostics, "create repository", err)
		return
	}
	r.fromAPI(ctx, res.JSON201, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *repositoryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state repositoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	res, err := r.api.GetRepositoryWithResponse(ctx, state.Name.ValueString())
	if err = check(res, err, http.StatusOK); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		apiError(&resp.Diagnostics, "read repository", err)
		return
	}
	r.fromAPI(ctx, res.JSON200, &state, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *repositoryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan repositoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	in := r.input(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	res, err := r.api.UpdateRepositoryWithResponse(ctx, plan.Name.ValueString(), in)
	if err = check(res, err, http.StatusOK); err != nil {
		apiError(&resp.Diagnostics, "update repository", err)
		return
	}
	r.fromAPI(ctx, res.JSON200, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *repositoryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state repositoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	res, err := r.api.DeleteRepositoryWithResponse(ctx, state.Name.ValueString())
	if err = check(res, err, http.StatusNoContent, http.StatusNotFound); err != nil {
		apiError(&resp.Diagnostics, "delete repository", err)
	}
}

func (r *repositoryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
