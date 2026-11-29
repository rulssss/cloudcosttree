# Example infrastructure

A typical small production web shop on AWS (VPC with a NAT gateway, an
Application Load Balancer in front of an Auto Scaling group, PostgreSQL on
RDS, Redis on ElastiCache, S3 + CloudFront for static assets), used to show
what CloudCostTree's pull request cost comments look like.

It is never deployed: the provider uses placeholder credentials, and
CloudCostTree only reads it to price it. Any pull request that changes this
directory gets an automatic comment from
[`.github/workflows/cloudcosttree.yml`](../.github/workflows/cloudcosttree.yml),
the same workflow you can copy into your own repository.
