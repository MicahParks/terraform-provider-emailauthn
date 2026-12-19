terraform {
  required_providers {
    emailauthn = {
      source = "MicahParks/emailauthn"
    }
  }
}

# The endpoint is the instance's public URL followed by /api. The token is a
# personal access token (ea_pat_…) or the instance's bootstrap token (ea_bt_…);
# leave it out of the configuration and set EMAILAUTHN_TOKEN instead.
provider "emailauthn" {
  endpoint = "https://auth.example.com/api"
}
