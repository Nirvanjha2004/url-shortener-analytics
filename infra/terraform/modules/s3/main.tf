resource "aws_s3_bucket" "analytics_lake" {
  bucket        = var.bucket_name
  force_destroy = var.environment != "prod"

  tags = {
    Name = var.bucket_name
    Role = "click-analytics-data-lake"
  }
}

resource "aws_s3_bucket_public_access_block" "analytics_lake" {
  bucket = aws_s3_bucket.analytics_lake.id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_server_side_encryption_configuration" "analytics_lake" {
  bucket = aws_s3_bucket.analytics_lake.id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

resource "aws_s3_bucket_versioning" "analytics_lake" {
  bucket = aws_s3_bucket.analytics_lake.id

  versioning_configuration {
    status = "Enabled"
  }
}

resource "aws_s3_bucket_lifecycle_configuration" "analytics_lake" {
  bucket = aws_s3_bucket.analytics_lake.id

  rule {
    id     = "archive-raw-clicks-to-glacier"
    status = "Enabled"

    filter {
      prefix = "clicks/"
    }

    transition {
      days          = 30
      storage_class = "STANDARD_IA"
    }

    transition {
      days          = 90
      storage_class = "GLACIER"
    }

    expiration {
      days = 365
    }
  }
}
