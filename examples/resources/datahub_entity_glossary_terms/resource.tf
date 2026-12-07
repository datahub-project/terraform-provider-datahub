resource "datahub_data_product" "orders" {
  data_product_id = "orders"
  name            = "Orders"
}

resource "datahub_glossary_term" "revenue" {
  term_id = "revenue"
  name    = "Revenue"
}

# Data products are the config entities that carry glossary terms. The
# resource manages only the terms it declares: terms added in the DataHub UI
# survive apply and destroy.
resource "datahub_entity_glossary_terms" "orders" {
  entity_urn         = datahub_data_product.orders.urn
  glossary_term_urns = [datahub_glossary_term.revenue.urn]
}
