module "vpc" {
  source = "./modules/vpc"

  project_name     = var.project_name
  vpc_cidr         = var.vpc_cidr
  ssh_allowed_cidr = var.ssh_allowed_cidr
}

module "s3" {
  source = "./modules/s3"

  bucket_name = var.s3_bucket_name
  environment = var.environment
}

module "compute" {
  source = "./modules/compute"

  project_name      = var.project_name
  instance_type     = var.instance_type
  key_pair_name     = var.key_pair_name
  subnet_id         = module.vpc.public_subnet_id
  security_group_id = module.vpc.k3s_security_group_id
  s3_bucket_arn     = module.s3.bucket_arn
}
