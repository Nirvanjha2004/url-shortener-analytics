output "instance_id" {
  value = aws_instance.k3s_node.id
}

output "public_ip" {
  value = aws_instance.k3s_node.public_ip
}

output "iam_role_arn" {
  value = aws_iam_role.k3s_node.arn
}
