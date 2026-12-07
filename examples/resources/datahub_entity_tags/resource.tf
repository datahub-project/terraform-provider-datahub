resource "datahub_tag" "pii" {
  tag_id = "pii"
  name   = "PII"
}

resource "datahub_tag" "finance_certified" {
  tag_id = "finance-certified"
  name   = "Finance Certified"
}

resource "datahub_glossary_term" "customer_email" {
  term_id = "customer-email"
  name    = "Customer Email"
}

# One resource per tagged entity. It manages only the tags it declares: tags
# added in the DataHub UI survive apply and destroy.
resource "datahub_entity_tags" "customer_email" {
  entity_urn = datahub_glossary_term.customer_email.urn
  tag_urns = [
    datahub_tag.pii.urn,
    datahub_tag.finance_certified.urn,
  ]
}
