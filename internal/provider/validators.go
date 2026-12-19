package provider

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var (
	originFormat = regexp.MustCompile(`^https?://[a-z0-9.-]+(:[0-9]{1,5})?$`)
	domainFormat = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)
	colorFormat  = regexp.MustCompile(`^#[0-9a-f]{6}$`)
	trimmed      = regexp.MustCompile(`^\S(.*\S)?$`)
	slugFormat   = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,30}[a-z0-9])?$`)
	httpsURL     = regexp.MustCompile(`^https://[^\s/?#@]+([/?#]\S*)?$`)
	emailFormat  = regexp.MustCompile(`^[^\sA-Z@]+@[^\sA-Z@]+\.[^\sA-Z@]+$`)
	webhookURL   = regexp.MustCompile(`^https?://[^\s/?#@]+([/?#]\S*)?$`)
	snsTopicARN  = regexp.MustCompile(`^arn:aws[a-z-]*:sns:[a-z0-9-]+:[0-9]{12}:[A-Za-z0-9_-]{1,256}(\.fifo)?$`)
	noColon      = regexp.MustCompile(`^[^:]*$`)
)

const webhookPasswordMinLength = 16

func projectValidator() validator.String {
	return stringvalidator.RegexMatches(projectName, "must be a project's resource name, projects/{project}, such as the id of an emailauthn_project")
}

func originValidator() validator.String {
	return stringvalidator.RegexMatches(originFormat, "must be an origin written as the instance stores it: a lowercase scheme://host[:port] with no path or trailing slash")
}

func domainValidator() validator.String {
	return stringvalidator.RegexMatches(domainFormat, "must be a lowercase domain with no @, such as example.com")
}

func trimmedValidator() validator.String {
	return stringvalidator.RegexMatches(trimmed, "must not be empty or begin or end with whitespace")
}

func clearableValidator() validator.String {
	return stringvalidator.Any(stringvalidator.OneOf(""), trimmedValidator())
}
