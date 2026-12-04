terraform {
  backend "s3" {
    bucket = "terraform-backend20240809213149202200000001"
    key    = "wgsltoy/wgsltoy/terraform.tfstate"
    region = "us-east-2"
  }
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

provider "aws" {
  region = "us-east-2"
}

data "aws_route53_zone" "zone" {
  name         = "wgsltoy.com"
  private_zone = false
}

/* Staging */
resource "aws_lightsail_instance" "staging" {
  name              = "wgsltoy-server"
  availability_zone = "us-east-2a"
  blueprint_id      = "debian_13"
  bundle_id         = "micro_3_0"
  ip_address_type   = "dualstack"
  key_pair_name     = "id_ed25519"

  add_on {
    type          = "AutoSnapshot"
    snapshot_time = "09:00"
    status        = "Enabled"
  }

  # replacing the instance loses the database on it
  lifecycle {
    prevent_destroy = true
  }
}

resource "aws_lightsail_static_ip" "staging" {
  name = "wgsltoy-server-1"
}

resource "aws_lightsail_static_ip_attachment" "staging" {
  static_ip_name = aws_lightsail_static_ip.staging.name
  instance_name  = aws_lightsail_instance.staging.name
}

resource "aws_lightsail_instance_public_ports" "staging" {
  instance_name = aws_lightsail_instance.staging.name

  dynamic "port_info" {
    for_each = [22, 80, 443]
    content {
      protocol   = "tcp"
      from_port  = port_info.value
      to_port    = port_info.value
      cidrs      = ["0.0.0.0/0"]
      ipv6_cidrs = ["::/0"]
    }
  }
}

resource "aws_route53_record" "staging" {
  zone_id = data.aws_route53_zone.zone.zone_id
  name    = "staging.wgsltoy.com"
  type    = "A"
  ttl     = 60
  records = [aws_lightsail_static_ip.staging.ip_address]
}

resource "aws_route53_record" "root" {
  zone_id = data.aws_route53_zone.zone.zone_id
  name    = "wgsltoy.com"
  type    = "A"
  ttl     = 60
  records = [aws_lightsail_static_ip.staging.ip_address]
}
