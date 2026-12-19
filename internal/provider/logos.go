package provider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	logoMaxBytes  = 512 << 10
	logoMaxPixels = 4000
	iconMinPixels = 32
	iconMaxPixels = 512
)

// logo pairs a logo's local file attribute with the attribute that holds the stored image's
// SHA-256, which is how a plan notices a changed file or a logo replaced outside Terraform. An icon
// is held to the square icon's rules.
type logo struct {
	path   string
	sha256 string
	icon   bool
}

func logoPathAttribute(what string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:            true,
		MarkdownDescription: "A local PNG or JPEG file to upload as " + what + ", read at plan time and compared with the stored image by SHA-256, so a changed file or an image replaced outside Terraform is uploaded again. An empty string removes it; left out, Terraform leaves the instance's image as it is.",
	}
}

func logoHashAttribute(what string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The stored " + what + "'s SHA-256 in lowercase hex, empty without one.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func sha256Hex(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func fileSHA256(name string) (string, []byte, error) {
	content, err := os.ReadFile(name)
	if err != nil {
		return "", nil, err
	}
	return sha256Hex(content), content, nil
}

// checkLogo holds a file to the rules the instance applies to an upload, so a file it would refuse
// fails the plan rather than an apply that has already written other changes.
func checkLogo(content []byte, icon bool) error {
	if len(content) == 0 || len(content) > logoMaxBytes {
		return fmt.Errorf("a logo is 1 byte to %d KB; this file is %d bytes", logoMaxBytes>>10, len(content))
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil {
		return errors.New("the file is not a PNG or JPEG image")
	}
	if icon {
		if format != "png" || cfg.Width != cfg.Height || cfg.Width < iconMinPixels || cfg.Width > iconMaxPixels {
			return fmt.Errorf("an icon is a square PNG of %d to %d pixels; this is a %d×%d %s", iconMinPixels, iconMaxPixels, cfg.Width, cfg.Height, format)
		}
		return nil
	}
	if cfg.Width > logoMaxPixels || cfg.Height > logoMaxPixels {
		return fmt.Errorf("the image is %d×%d; a logo is at most %d pixels on a side", cfg.Width, cfg.Height, logoMaxPixels)
	}
	return nil
}

// planLogos sets each configured logo's planned hash: the file's, empty for an empty path, unknown
// while the path is. A logo whose path is left out keeps the hash in state.
func planLogos(ctx context.Context, plan *tfsdk.Plan, logos []logo, diags *diag.Diagnostics) {
	for _, l := range logos {
		var file types.String
		diags.Append(plan.GetAttribute(ctx, path.Root(l.path), &file)...)
		var hash types.String
		switch {
		case file.IsNull():
			continue
		case file.IsUnknown():
			hash = types.StringUnknown()
		case file.ValueString() == "":
			hash = types.StringValue("")
		default:
			sum, content, err := fileSHA256(file.ValueString())
			if err != nil {
				diags.AddAttributeError(path.Root(l.path), "Unreadable logo", err.Error())
				continue
			}
			if err := checkLogo(content, l.icon); err != nil {
				diags.AddAttributeError(path.Root(l.path), "Unusable logo", file.ValueString()+": "+err.Error())
				continue
			}
			hash = types.StringValue(sum)
		}
		diags.Append(plan.SetAttribute(ctx, path.Root(l.sha256), hash)...)
	}
}

// logoContent reads a logo for an upload and checks it is the file the plan hashed.
func logoContent(file, planned string) ([]byte, error) {
	sum, content, err := fileSHA256(file)
	if err != nil {
		return nil, err
	}
	if planned != "" && sum != planned {
		return nil, fmt.Errorf("%s changed after the plan read it: run the plan again", file)
	}
	return content, nil
}
