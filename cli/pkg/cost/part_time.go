package cost

import (
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// MonthlyFromHourly is the monthly cost of a resource whose HourlyRate is
// hourly. One that runs part of the month (HoursPerMonth) pays its running
// rate for those hours, and for the rest only what AWS bills while it is
// stopped.
func (p *PriceCatalog) MonthlyFromHourly(resource model.Resource, hourly float64) float64 {
	hours := resource.HoursPerMonth
	if hours <= 0 {
		return hourly * HoursPerMonth
	}
	if hours >= HoursPerMonth {
		return hourly * hours
	}
	return hourly*hours + p.stoppedHourly(resource, hourly)*(HoursPerMonth-hours)
}

// stoppedHourly is the part of hourly that a stopped resource still pays:
//   - a database: its storage, provisioned IOPS, backups and public IPv4
//     address (RDS User Guide, "Stopping an Amazon RDS DB instance
//     temporarily"; Aurora: its cluster storage and backups);
//   - an EC2 instance: its volumes and Elastic IPs (the public address AWS
//     assigned is released).
//
// Everything else stops being billed with the resource (a Fargate task, an
// Auto Scaling group's instances).
func (p *PriceCatalog) stoppedHourly(resource model.Resource, hourly float64) float64 {
	running := resource
	switch strings.ToLower(resource.Type) {
	case "rds", "rds_cluster", "rds_cluster_instance":
		running.PublicIPv4Count = 0
		running.AuroraStorageGB = 0
		running.BackupStorage = 0
	case "ec2":
	default:
		return 0
	}
	running.SizeGB, running.IOPS, running.Throughput = 0, 0, 0
	running.SnapshotSize, running.ElasticIPs = 0, 0
	// What is left without them is the running part.
	compute, err := p.HourlyRate(running)
	if err != nil || compute > hourly {
		return 0
	}
	return hourly - compute
}

// MinLoadBalancerIPv4s is the fewest public IPv4 addresses an internet-facing
// load balancer of this kind has: one per Availability Zone, and an Application
// Load Balancer needs two zones. A Gateway Load Balancer is never public.
func MinLoadBalancerIPv4s(kind string) int {
	switch kind {
	case "alb":
		return 2
	case "gwlb":
		return 0
	}
	return 1
}
