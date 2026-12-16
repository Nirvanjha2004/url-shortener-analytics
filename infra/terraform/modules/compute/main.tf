data "aws_ami" "ubuntu_2404" {
  most_recent = true
  owners      = ["099720109477"] # Canonical

  filter {
    name   = "name"
    values = ["ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-amd64-server-*"]
  }

  filter {
    name   = "virtualization-type"
    values = ["hvm"]
  }
}

data "aws_iam_policy_document" "ec2_assume_role" {
  statement {
    effect  = "Allow"
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["ec2.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "k3s_node" {
  name               = "${var.project_name}-k3s-node-role"
  assume_role_policy = data.aws_iam_policy_document.ec2_assume_role.json
}

data "aws_iam_policy_document" "s3_analytics_write" {
  statement {
    sid    = "ListAnalyticsBucket"
    effect = "Allow"
    actions = [
      "s3:ListBucket",
      "s3:GetBucketLocation",
    ]
    resources = [var.s3_bucket_arn]
  }

  statement {
    sid    = "WritePartitionedClickLogs"
    effect = "Allow"
    actions = [
      "s3:PutObject",
      "s3:GetObject",
    ]
    resources = ["${var.s3_bucket_arn}/clicks/*"]
  }
}

resource "aws_iam_role_policy" "s3_analytics_write" {
  name   = "${var.project_name}-s3-analytics-write"
  role   = aws_iam_role.k3s_node.id
  policy = data.aws_iam_policy_document.s3_analytics_write.json
}

resource "aws_iam_instance_profile" "k3s_node" {
  name = "${var.project_name}-k3s-instance-profile"
  role = aws_iam_role.k3s_node.name
}

resource "aws_instance" "k3s_node" {
  ami                         = data.aws_ami.ubuntu_2404.id
  instance_type               = var.instance_type
  subnet_id                   = var.subnet_id
  vpc_security_group_ids      = [var.security_group_id]
  key_name                    = var.key_pair_name
  iam_instance_profile        = aws_iam_instance_profile.k3s_node.name
  associate_public_ip_address = true

  root_block_device {
    volume_size           = 30
    volume_type           = "gp3"
    encrypted             = true
    delete_on_termination = true
  }

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 2 # Required so K3s pods can access IMDSv2 credentials
  }

  tags = {
    Name = "${var.project_name}-k3s-node"
  }
}
