# Web app

Load balancer → ECS Fargate (ARM) → RDS PostgreSQL (Graviton). No NAT gateway.

| | dev | prod |
|---|---|---|
| Load balancer | $24.31 | $35.41 |
| Containers | 1 × 0.25 vCPU, $2.91 | 2 × 0.5 vCPU, $36.14 |
| Database | db.t4g.micro, $5.43 | db.t4g.medium Multi-AZ, $106.40 |
| Logs | $0.25 | $5.00 |
| **Total a month** | **$32.90** | **$182.94** |

The load balancer and the containers include their public IPv4 addresses, $3.65
a month each: two for the load balancer and one per task.

Not in the total:

- **The database password** in Secrets Manager: $0.40.
- **Extra tasks** when the autoscaling adds them, and data transfer.
- **dev's Spot discount:** AWS publishes no fixed Fargate Spot rate, so dev's
  containers are shown at the on-demand one.

## dev sleeps nights and weekends

A schedule stops dev's containers and database outside 9:00-18:00 UTC, Monday to
Friday: they run about 196 of the 730 hours of a month. CloudCostTree reads the
schedule, so the total above includes it. Always on, dev would cost **$49.40**.
The load balancer can't be stopped, and a stopped database still pays its
storage. Change `local.on` and `local.off` to your hours.

## What CloudCostTree still suggests

**In prod, a single zone for the database** ($53.20 a month). Multi-AZ is kept
on purpose: without it, a failure of that zone takes the site down.

Once prod's size is stable, look at Savings Plans and Reserved Instances: they
are a purchase, not configuration, so they aren't here.

## No NAT gateway

The tasks have public IPs, and a security group that only lets the load balancer
in. A NAT gateway costs $32.85 a month per zone, plus $0.045 per GB. If your
rules forbid public IPs on the tasks, move them to private subnets and add one.

## Before real users

The listener is plain HTTP, so it works without a domain. Add an ACM certificate
(free), an HTTPS listener and a redirect. `var.image` must be built for arm64.
