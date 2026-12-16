output "vpc_id" {
  description = "ID of the created VPC"
  value       = module.vpc.vpc_id
}

output "s3_analytics_bucket" {
  description = "Name of the S3 analytics data lake bucket"
  value       = module.s3.bucket_name
}

output "k3s_node_public_ip" {
  description = "Public IPv4 address of the K3s EC2 node (use in Ansible inventory)"
  value       = module.compute.public_ip
}

output "ssh_command" {
  description = "Quick SSH command for the K3s node"
  value       = "ssh -i ~/.ssh/${var.key_pair_name}.pem ubuntu@${module.compute.public_ip}"
}
