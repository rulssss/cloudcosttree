provider "aws" {
  region = var.region
}

resource "aws_elasticache_replication_group" "main" {
  replication_group_id = "cache"
  description          = "Redis replication group"
  node_type            = var.node_type
  num_cache_clusters   = var.num_cache_clusters
  region               = var.region
}
