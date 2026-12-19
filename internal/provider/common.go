package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"uuid"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
)

const (
	projectPattern = `projects/[^/]+`
	idSegment      = `[^/]+`
	hintMinLength  = 12
)

var (
	projectName = regexp.MustCompile(`^` + projectPattern + `$`)
	pemFooter   = regexp.MustCompile(`-----END [A-Z ]+-----\s*$`)
)

// providerData is what a configured provider hands its resources and data sources: the client,
// and the instance's event types, listed once per provider instance.
type providerData struct {
	client *client.Client
	events *eventCatalog
}

type resourceBase struct {
	client *client.Client
	events *eventCatalog
}

func (b *resourceBase) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if data := configured(req.ProviderData, &resp.Diagnostics); data != nil {
		b.client, b.events = data.client, data.events
	}
}

type dataSourceBase struct {
	client *client.Client
}

func (b *dataSourceBase) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if data := configured(req.ProviderData, &resp.Diagnostics); data != nil {
		b.client = data.client
	}
}

func configured(data any, diags *diag.Diagnostics) *providerData {
	if data == nil {
		return nil
	}
	d, ok := data.(*providerData)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("expected *providerData, got %T", data))
	}
	return d
}

func requestID() *string {
	id := uuid.New().String()
	return &id
}

func mask(paths []string) *fieldmaskpb.FieldMask {
	return &fieldmaskpb.FieldMask{Paths: paths}
}

func failed(diags *diag.Diagnostics, action string, err error) {
	detail := err.Error()
	if errors.Is(err, client.ErrMayHaveApplied) {
		detail = "The instance did not answer the first attempt, which may have made the change; run the plan again to see what is left to apply.\n\n" + detail
	} else if reason, _ := client.Reason(err); reason == client.EtagMismatch {
		detail = "It changed outside Terraform since the last refresh; run the plan again to see the change, then apply.\n\n" + detail
	}
	diags.AddError(action, detail)
}

func gone(ctx context.Context, resp *resource.ReadResponse, name string) {
	tflog.Warn(ctx, "removing a resource deleted outside Terraform from state", map[string]any{"name": name})
	resp.State.RemoveResource(ctx)
}

func childPattern(segments ...string) *regexp.Regexp {
	return regexp.MustCompile(`^` + projectPattern + `/` + strings.Join(segments, "/") + `$`)
}

func projectOf(name string) string {
	parts := strings.SplitN(name, "/", 3)
	if len(parts) < 2 {
		return ""
	}
	return parts[0] + "/" + parts[1]
}

func importName(ctx context.Context, pattern *regexp.Regexp, example string, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !pattern.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("%q is not a resource name shaped like %s", req.ID, example))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	if pattern != projectName {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project"), projectOf(req.ID))...)
	}
}

func known(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// differs reports whether a planned value is set and changes the prior one, comparing durations and
// times by what they mean rather than how they are written.
func differs(plan, prior attr.Value) bool {
	if !known(plan) {
		return false
	}
	if !known(prior) {
		return true
	}
	switch p := plan.(type) {
	case timetypes.GoDuration:
		equal, _ := p.StringSemanticEquals(context.Background(), prior.(timetypes.GoDuration))
		return !equal
	case timetypes.RFC3339:
		return !sameInstant(p, prior.(timetypes.RFC3339))
	}
	return !plan.Equal(prior)
}

type changes struct {
	paths []string
}

func (c *changes) check(plan, prior attr.Value, name string) bool {
	if !differs(plan, prior) {
		return false
	}
	c.paths = append(c.paths, name)
	return true
}

func stringList(values []string) types.List {
	elems := make([]attr.Value, len(values))
	for i, v := range values {
		elems[i] = types.StringValue(v)
	}
	return types.ListValueMust(types.StringType, elems)
}

func stringSet(values []string) types.Set {
	elems := make([]attr.Value, len(values))
	for i, v := range values {
		elems[i] = types.StringValue(v)
	}
	return types.SetValueMust(types.StringType, elems)
}

func listStrings(v types.List) []string {
	return elementStrings(v.Elements())
}

func setStrings(v types.Set) []string {
	return elementStrings(v.Elements())
}

func elementStrings(elems []attr.Value) []string {
	out := make([]string, 0, len(elems))
	for _, e := range elems {
		if s, ok := e.(types.String); ok && known(s) {
			out = append(out, s.ValueString())
		}
	}
	return out
}

func duration(v timetypes.GoDuration) *durationpb.Duration {
	d, _ := v.ValueGoDuration()
	return durationpb.New(d)
}

func durationValue(d *durationpb.Duration) timetypes.GoDuration {
	return timetypes.NewGoDurationValue(d.AsDuration())
}

func enumPrefix(d protoreflect.EnumDescriptor) string {
	return strings.TrimSuffix(string(d.Values().ByNumber(0).Name()), "UNSPECIFIED")
}

func enumText(e protoreflect.Enum) string {
	if e.Number() == 0 {
		return ""
	}
	value := e.Descriptor().Values().ByNumber(e.Number())
	if value == nil {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(string(value.Name()), enumPrefix(e.Descriptor())))
}

func enumNumber(d protoreflect.EnumDescriptor, text string) protoreflect.EnumNumber {
	value := d.Values().ByName(protoreflect.Name(enumPrefix(d) + strings.ToUpper(text)))
	if value == nil {
		return 0
	}
	return value.Number()
}

func enumTexts(d protoreflect.EnumDescriptor) []string {
	var out []string
	for i := range d.Values().Len() {
		value := d.Values().Get(i)
		if value.Number() != 0 {
			out = append(out, strings.ToLower(strings.TrimPrefix(string(value.Name()), enumPrefix(d))))
		}
	}
	return out
}

func enumString(e protoreflect.Enum) types.String {
	text := enumText(e)
	if text == "" {
		return types.StringNull()
	}
	return types.StringValue(text)
}

func joinValues(d protoreflect.EnumDescriptor) string {
	return strings.Join(enumTexts(d), "`, `")
}

func enumOf[E interface {
	~int32
	Descriptor() protoreflect.EnumDescriptor
}](text string) E {
	var zero E
	return E(enumNumber(zero.Descriptor(), text))
}

// secretHint is the hint the instance shows for a write-only secret: its last four characters once a
// PEM footer and surrounding space are dropped, or nothing for a secret shorter than 12.
func secretHint(secret string) string {
	runes := []rune(strings.TrimSpace(pemFooter.ReplaceAllString(secret, "")))
	if len(runes) < hintMinLength {
		return ""
	}
	return string(runes[len(runes)-4:])
}

// keptSecret carries a write-only secret forward from state unless the instance shows it is no
// longer set, so the next plan sends the configured value again.
func keptSecret(prior types.String, set bool) types.String {
	if !known(prior) || prior.ValueString() == "" {
		return prior
	}
	if !set {
		return types.StringNull()
	}
	return prior
}

// keptHintedSecret is keptSecret for a secret the instance also hints at: a hint other than the one
// the kept value would have means the secret was changed outside Terraform.
func keptHintedSecret(prior types.String, set bool, hint string) types.String {
	if known(prior) && prior.ValueString() != "" && secretHint(prior.ValueString()) != hint {
		return types.StringNull()
	}
	return keptSecret(prior, set)
}

func sameInstant(a, b timetypes.RFC3339) bool {
	at, aDiags := a.ValueRFC3339Time()
	bt, bDiags := b.ValueRFC3339Time()
	return !aDiags.HasError() && !bDiags.HasError() && at.Equal(bt)
}
