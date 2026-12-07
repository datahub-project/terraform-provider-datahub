# __generated__ by Terraform
# Please review these resources and move them into your main configuration files.

# __generated__ by Terraform from "urn:li:dataHubSecret:DBT_CLOUD_SECRET_FICTION_BANK"
resource "datahub_secret" "dbt_cloud_secret_fiction_bank" {
  description = null
  name        = "DBT_CLOUD_SECRET_FICTION_BANK"
  value       = var.dbt_cloud_secret_fiction_bank_value
  # sensitive
  value_wo_version = 1
}

# __generated__ by Terraform from "urn:li:dataHubConnection:da45c888-ef22-4a16-8a4e-85c0ee539c80"
resource "datahub_connection" "r_da45c888_ef22_4a16_8a4e_85c0ee539c80" {
  config_wo_version = 1
  connection_id     = "da45c888-ef22-4a16-8a4e-85c0ee539c80"
  name              = "databricks"

    # Add ONE of the following platform blocks with your credentials,
    # then run: terraform plan
    #
    # databricks {
    #   workspace_url = ""
    #   token         = ""
    #   http_path     = ""
    #   catalog       = ""  # optional
    # }
    # snowflake {
    #   account_id    = ""
    #   warehouse     = ""
    #   username      = ""
    #   password      = ""
    # }
    # bigquery {
    #   project       = ""
    #   private_key   = ""
    # }
    # dataplex {
    #   project       = ""
    #   private_key   = ""
    # }
    # redshift {
    #   host          = ""
    #   port          = 5439
    #   database      = ""
    #   username      = ""
    #   password      = ""
    # }
    # unity_catalog {
    #   workspace_url = ""
    #   token         = ""
    # }
    # raw_config {
    #   blob = jsonencode({})
    # }
}
