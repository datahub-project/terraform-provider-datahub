# Import by the data product's URN. Every glossary term then on it is adopted,
# so drop one from the configuration afterwards and the next apply removes it.
terraform import datahub_entity_glossary_terms.orders 'urn:li:dataProduct:orders'
