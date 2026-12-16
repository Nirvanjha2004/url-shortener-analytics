variable "project_name" {
  description = "Base name for all AWS resources"
  type        = string
  default     = "url-shortener-analytics"
}

variable "environment" {
  description = "Deployment environment (dev, staging, prod)"
  type        = string
  default     = "dev"
}

variable "aws_region" {
  description = "AWS region for provisioning"
  type        = string
  default     = "ap-south-1"
}

variable "vpc_cidr" {
  description = "CIDR block for the VPC"
  type        = string
  default     = "10.20.0.0/16"
}

variable "ssh_allowed_cidr" {
  description = "CIDR allowed to SSH into the K3s EC2 node (restrict to your IP /32)"
  type        = string
  default     = "0.0.0.0/0"
}

variable "instance_type" {
  description = "EC2 instance type for K3s single-node Kubernetes"
  type        = string
  default     = "t3.medium"
}

variable "key_pair_name" {
  description = "Existing AWS EC2 key pair name for SSH/Ansible access"
  type        = string
}

variable "s3_bucket_name" {
  description = "Globally unique S3 bucket name for raw click analytics archival"
  type        = string
}
