# The client secret is returned only when it is created, so an imported
# client's client_secret attribute is null until the next rotation.
terraform import emailauthn_oidc_client.web projects/0193e0a4-6f3c-7d2e-9b1a-2f4c8e6d1a5b/oidcClients/0193e0ab-6172-7384-9f90-0b1c2d3e4f50
