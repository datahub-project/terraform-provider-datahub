# Import by the tagged entity's URN. Every tag then present on the entity is
# adopted, so drop one from the configuration afterwards and the next apply
# removes it from DataHub.
terraform import datahub_entity_tags.customer_email 'urn:li:glossaryTerm:customer-email'
