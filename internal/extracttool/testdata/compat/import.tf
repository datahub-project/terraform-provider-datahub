terraform {
  required_providers {
    datahub = {
      source  = "datahub-project/datahub"
      version = ">= 0.30.0"
    }
  }
}

# Provider reads DATAHUB_GMS_URL and DATAHUB_GMS_TOKEN from the environment.
provider "datahub" {}

# --- datahub_ingestion_source ---

import {
  to = datahub_ingestion_source.source_alpha
  id = "source-alpha"
}

# --- datahub_connection ---

import {
  to = datahub_connection.r_4c7cf6d3_5720_443c_bdbf_febd5c7644a8
  id = "4c7cf6d3-5720-443c-bdbf-febd5c7644a8"
}

# --- datahub_tag ---

import {
  to = datahub_tag.pii
  id = "pii"
}

# --- datahub_secret ---

import {
  to = datahub_secret.my_secret
  id = "urn:li:dataHubSecret:MY_SECRET"
}
