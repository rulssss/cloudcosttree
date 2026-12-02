# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: MPL-2.0

# Output declarations

output "vpc_id" {
  description = "ID of project VPC"
  value       = module.vpc.vpc_id
}

output "lb_url" {
  description = "URL of load balancer"
  value       = "http://${module.elb_http.elb_dns_name}/"
}

output "web_server_count" {
  description = "Number of web servers provisioned"
  value       = length(module.ec2_instances.instance_ids)
}

output "db_username" {
  description = "Database administrator username"
  value       = aws_db_instance.database.username
  sensitive   = true
}

output "db_password" {
  description = "Database administrator password"
  value       = aws_db_instance.database.password
  sensitive   = true
}


/* I use here terraform output db_password, and terraform print my password
it does not mind the sensitive = true, but it is a good practice to 
use sensitive = true to avoid printing the password in the console. 

I can save the state file with: terraform state pull > terraform.tfstate
and you can see that in therminal with: grep --after-context=10 outputs terraform.tfstate.

-- The sensitive argument for outputs can help avoid inadvertent 
exposure of those values. However, you must still keep your Terraform 
state secure to avoid exposing these values.

You can Generate machine-readable output with terraform output -json.
*/


