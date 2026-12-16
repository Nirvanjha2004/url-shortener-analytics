output "bucket_name" {
  value = aws_s3_bucket.analytics_lake.id
}

output "bucket_arn" {
  value = aws_s3_bucket.analytics_lake.arn
}
