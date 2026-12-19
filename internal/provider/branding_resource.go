package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/proto"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
)

var (
	_ resource.ResourceWithConfigure   = (*brandingResource)(nil)
	_ resource.ResourceWithImportState = (*brandingResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*brandingResource)(nil)

	brandingName  = childPattern("branding")
	brandingLogos = []logo{
		{path: "logo_path", sha256: "logo_sha256"},
		{path: "logo_dark_path", sha256: "logo_dark_sha256"},
		{path: "icon_path", sha256: "icon_sha256", icon: true},
	}
)

type brandingResource struct {
	resourceBase
}

func newBrandingResource() resource.Resource {
	return &brandingResource{}
}

type brandingModel struct {
	ID             types.String `tfsdk:"id"`
	Project        types.String `tfsdk:"project"`
	ProductName    types.String `tfsdk:"product_name"`
	BrandColor     types.String `tfsdk:"brand_color"`
	LogoLinkURI    types.String `tfsdk:"logo_link_uri"`
	FooterText     types.String `tfsdk:"footer_text"`
	TermsURI       types.String `tfsdk:"terms_uri"`
	PrivacyURI     types.String `tfsdk:"privacy_uri"`
	SupportURI     types.String `tfsdk:"support_uri"`
	LogoPath       types.String `tfsdk:"logo_path"`
	LogoDarkPath   types.String `tfsdk:"logo_dark_path"`
	IconPath       types.String `tfsdk:"icon_path"`
	LogoURI        types.String `tfsdk:"logo_uri"`
	LogoDarkURI    types.String `tfsdk:"logo_dark_uri"`
	IconURI        types.String `tfsdk:"icon_uri"`
	LogoSHA256     types.String `tfsdk:"logo_sha256"`
	LogoDarkSHA256 types.String `tfsdk:"logo_dark_sha256"`
	IconSHA256     types.String `tfsdk:"icon_sha256"`
	Etag           types.String `tfsdk:"etag"`
}

func (m *brandingModel) fill(b *adminv1.Branding) {
	m.ID = types.StringValue(b.GetName())
	m.Project = types.StringValue(projectOf(b.GetName()))
	m.ProductName = types.StringValue(b.GetProductName())
	m.BrandColor = types.StringValue(b.GetBrandColor())
	m.LogoLinkURI = types.StringValue(b.GetLogoLinkUri())
	m.FooterText = types.StringValue(b.GetFooterText())
	m.TermsURI = types.StringValue(b.GetTermsUri())
	m.PrivacyURI = types.StringValue(b.GetPrivacyUri())
	m.SupportURI = types.StringValue(b.GetSupportUri())
	m.LogoURI = types.StringValue(b.GetLogoUri())
	m.LogoDarkURI = types.StringValue(b.GetLogoDarkUri())
	m.IconURI = types.StringValue(b.GetIconUri())
	m.LogoSHA256 = types.StringValue(b.GetLogoSha256())
	m.LogoDarkSHA256 = types.StringValue(b.GetLogoDarkSha256())
	m.IconSHA256 = types.StringValue(b.GetIconSha256())
	m.Etag = types.StringValue(b.GetEtag())
}

// keep copies what the instance computes from prior, for an update that made no call.
func (m *brandingModel) keep(prior brandingModel) {
	m.LogoURI, m.LogoDarkURI, m.IconURI = prior.LogoURI, prior.LogoDarkURI, prior.IconURI
	m.LogoSHA256, m.LogoDarkSHA256, m.IconSHA256 = prior.LogoSHA256, prior.LogoDarkSHA256, prior.IconSHA256
	m.Etag = prior.Etag
}

func (m brandingModel) changes(prior brandingModel) (*adminv1.Branding, []string) {
	b := &adminv1.Branding{}
	var c changes
	if c.check(m.ProductName, prior.ProductName, "product_name") {
		b.SetProductName(m.ProductName.ValueString())
	}
	if c.check(m.BrandColor, prior.BrandColor, "brand_color") {
		b.SetBrandColor(m.BrandColor.ValueString())
	}
	if c.check(m.LogoLinkURI, prior.LogoLinkURI, "logo_link_uri") {
		b.SetLogoLinkUri(m.LogoLinkURI.ValueString())
	}
	if c.check(m.FooterText, prior.FooterText, "footer_text") {
		b.SetFooterText(m.FooterText.ValueString())
	}
	if c.check(m.TermsURI, prior.TermsURI, "terms_uri") {
		b.SetTermsUri(m.TermsURI.ValueString())
	}
	if c.check(m.PrivacyURI, prior.PrivacyURI, "privacy_uri") {
		b.SetPrivacyUri(m.PrivacyURI.ValueString())
	}
	if c.check(m.SupportURI, prior.SupportURI, "support_uri") {
		b.SetSupportUri(m.SupportURI.ValueString())
	}
	return b, c.paths
}

func httpsSetting(description string) schema.StringAttribute {
	return textSetting(description+" An `https` URL; an empty string clears it.", stringvalidator.Any(
		stringvalidator.OneOf(""),
		stringvalidator.RegexMatches(httpsURL, "must be an https URL"),
	))
}

func (r *brandingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_branding"
}

func (r *brandingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "How a project's emails and hosted sign-in page look. One per project; an attribute left out keeps the instance's value, and an empty string clears a text or link. Logos upload from local files: `logo_path`, `logo_dark_path`, and `icon_path`." + resetNote("the product name, color, links, and footer, and deletes every logo; customized email copy is kept"),
		Attributes: map[string]schema.Attribute{
			"id":               idAttribute("projects/{project}/branding"),
			"project":          projectAttribute(),
			"product_name":     textSetting("Replaces `{product}` in email copy; the authenticator app's issuer and the passkey relying party's name. The instance defaults it to the project's name.", trimmedValidator(), stringvalidator.UTF8LengthAtMost(100)),
			"brand_color":      textSetting("The emails' and hosted page's accent, a lowercase `#rrggbb` legible on white.", stringvalidator.RegexMatches(colorFormat, "must be a lowercase #rrggbb color")),
			"logo_link_uri":    httpsSetting("Where the logo links."),
			"footer_text":      textSetting("A line beneath emails and the hosted card, at most 300 characters.", clearableValidator(), stringvalidator.UTF8LengthAtMost(300)),
			"terms_uri":        httpsSetting("The terms linked beneath the hosted card and in the UI components."),
			"privacy_uri":      httpsSetting("The privacy policy linked beneath the hosted card and in the UI components."),
			"support_uri":      httpsSetting("The support page linked beneath the hosted card and in the UI components."),
			"logo_path":        logoPathAttribute("the logo for light backgrounds, at most 512 KB and 4000 pixels on a side"),
			"logo_dark_path":   logoPathAttribute("the logo for dark backgrounds, with the same limits"),
			"icon_path":        logoPathAttribute("the square icon, the hosted page's favicon and the UI components' compact mark: a PNG of 32 to 512 pixels"),
			"logo_uri":         schema.StringAttribute{Computed: true, MarkdownDescription: "The light logo's URL; the dark logo's without a light one; empty without either."},
			"logo_dark_uri":    schema.StringAttribute{Computed: true, MarkdownDescription: "The dark logo's URL, empty without one."},
			"icon_uri":         schema.StringAttribute{Computed: true, MarkdownDescription: "The square icon's URL, empty without one."},
			"logo_sha256":      logoHashAttribute("light logo"),
			"logo_dark_sha256": logoHashAttribute("dark logo"),
			"icon_sha256":      logoHashAttribute("icon"),
			"etag":             etagAttribute("branding"),
		},
	}
}

func (r *brandingResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	planLogos(ctx, &resp.Plan, brandingLogos, &resp.Diagnostics)
	if req.State.Raw.IsNull() || resp.Diagnostics.HasError() {
		return
	}
	var plan, state brandingModel
	resp.Diagnostics.Append(resp.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if differs(plan.LogoSHA256, state.LogoSHA256) || differs(plan.LogoDarkSHA256, state.LogoDarkSHA256) || differs(plan.IconSHA256, state.IconSHA256) || plan.LogoSHA256.IsUnknown() || plan.LogoDarkSHA256.IsUnknown() || plan.IconSHA256.IsUnknown() {
		for _, name := range []string{"logo_uri", "logo_dark_uri", "icon_uri", "etag"} {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(name), types.StringUnknown())...)
		}
	}
}

func (r *brandingResource) get(ctx context.Context, name string) (*adminv1.Branding, error) {
	got, err := client.Call(ctx, r.client.Branding.GetBranding, adminv1.GetBrandingRequest_builder{Name: proto.String(name)}.Build())
	return got.GetBranding(), err
}

// apply writes the attributes whose planned value differs from prior, then makes each configured
// logo match its file. It returns the branding after the last call, nil when it made none or failed.
func (r *brandingResource) apply(ctx context.Context, plan, prior brandingModel, diags *diag.Diagnostics) *adminv1.Branding {
	var latest *adminv1.Branding
	if update, paths := plan.changes(prior); len(paths) > 0 {
		update.SetName(prior.ID.ValueString())
		update.SetEtag(prior.Etag.ValueString())
		updated, err := client.Call(ctx, r.client.Branding.UpdateBranding, adminv1.UpdateBrandingRequest_builder{Branding: update, UpdateMask: mask(paths)}.Build())
		if err != nil {
			failed(diags, "Updating the branding", err)
			return nil
		}
		latest = updated.GetBranding()
		prior.fill(latest)
	}
	etag := prior.Etag.ValueString()
	logos := []struct {
		file, planned, stored types.String
		variant               adminv1.LogoVariant
	}{
		{plan.LogoPath, plan.LogoSHA256, prior.LogoSHA256, adminv1.LogoVariant_LOGO_VARIANT_LIGHT},
		{plan.LogoDarkPath, plan.LogoDarkSHA256, prior.LogoDarkSHA256, adminv1.LogoVariant_LOGO_VARIANT_DARK},
		{plan.IconPath, plan.IconSHA256, prior.IconSHA256, adminv1.LogoVariant_LOGO_VARIANT_ICON},
	}
	for _, l := range logos {
		if !known(l.file) {
			continue
		}
		name, variant := proto.String(prior.ID.ValueString()), l.variant.Enum()
		if l.file.ValueString() == "" {
			if l.stored.ValueString() == "" {
				continue
			}
			deleted, err := client.Call(ctx, r.client.Branding.DeleteLogo, adminv1.DeleteLogoRequest_builder{Name: name, Variant: variant, Etag: proto.String(etag)}.Build())
			if err != nil {
				failed(diags, "Removing the branding's "+enumText(l.variant)+" logo", err)
				return nil
			}
			latest = deleted.GetBranding()
			etag = latest.GetEtag()
			continue
		}
		content, err := logoContent(l.file.ValueString(), l.planned.ValueString())
		if err != nil {
			diags.AddError("Reading the branding's "+enumText(l.variant)+" logo", err.Error())
			return nil
		}
		if sha256Hex(content) == l.stored.ValueString() {
			continue
		}
		uploaded, err := client.Call(ctx, r.client.Branding.UploadLogo, adminv1.UploadLogoRequest_builder{Name: name, Variant: variant, Content: content, Etag: proto.String(etag)}.Build())
		if err != nil {
			failed(diags, "Uploading the branding's "+enumText(l.variant)+" logo", err)
			return nil
		}
		latest = uploaded.GetBranding()
		etag = latest.GetEtag()
	}
	return latest
}

func (r *brandingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan brandingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.get(ctx, plan.Project.ValueString()+"/branding")
	if err != nil {
		failed(&resp.Diagnostics, "Reading the branding", err)
		return
	}
	state := brandingModel{LogoPath: plan.LogoPath, LogoDarkPath: plan.LogoDarkPath, IconPath: plan.IconPath}
	state.fill(current)
	latest := r.apply(ctx, plan, state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if latest != nil {
		state.fill(latest)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *brandingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state brandingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.get(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		gone(ctx, resp, state.ID.ValueString())
		return
	}
	if err != nil {
		failed(&resp.Diagnostics, "Reading the branding", err)
		return
	}
	state.fill(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *brandingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state brandingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	latest := r.apply(ctx, plan, state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if latest != nil {
		plan.fill(latest)
	} else {
		plan.keep(state)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *brandingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state brandingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := client.Call(ctx, r.client.Branding.ResetBranding, adminv1.ResetBrandingRequest_builder{
		Name: proto.String(state.ID.ValueString()),
		Etag: proto.String(state.Etag.ValueString()),
	}.Build())
	if err != nil && !client.IsNotFound(err) {
		failed(&resp.Diagnostics, "Resetting the branding", err)
	}
}

func (r *brandingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importName(ctx, brandingName, "projects/{project}/branding", req, resp)
}
