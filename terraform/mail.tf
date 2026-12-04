/* Mail, sent through SES (docs/adr/002-Email-Verification.md) */
resource "aws_sesv2_email_identity" "root" {
  email_identity = "wgsltoy.com"
}

resource "aws_route53_record" "dkim" {
  # SES always issues three DKIM tokens
  count   = 3
  zone_id = data.aws_route53_zone.zone.zone_id
  name    = "${aws_sesv2_email_identity.root.dkim_signing_attributes[0].tokens[count.index]}._domainkey.wgsltoy.com"
  type    = "CNAME"
  ttl     = 600
  records = ["${aws_sesv2_email_identity.root.dkim_signing_attributes[0].tokens[count.index]}.dkim.amazonses.com"]
}

# bounces go to mail.wgsltoy.com instead of amazonses.com, so SPF aligns with the From domain too
resource "aws_sesv2_email_identity_mail_from_attributes" "root" {
  email_identity         = aws_sesv2_email_identity.root.email_identity
  mail_from_domain       = "mail.wgsltoy.com"
  behavior_on_mx_failure = "USE_DEFAULT_VALUE"
}

resource "aws_route53_record" "mail_from_mx" {
  zone_id = data.aws_route53_zone.zone.zone_id
  name    = "mail.wgsltoy.com"
  type    = "MX"
  ttl     = 600
  records = ["10 feedback-smtp.us-east-2.amazonses.com"]
}

resource "aws_route53_record" "mail_from_spf" {
  zone_id = data.aws_route53_zone.zone.zone_id
  name    = "mail.wgsltoy.com"
  type    = "TXT"
  ttl     = 600
  records = ["v=spf1 include:amazonses.com ~all"]
}

# monitoring only, nothing is rejected
resource "aws_route53_record" "dmarc" {
  zone_id = data.aws_route53_zone.zone.zone_id
  name    = "_dmarc.wgsltoy.com"
  type    = "TXT"
  ttl     = 600
  records = ["v=DMARC1; p=none"]
}

# The app's sender. Lightsail has no instance roles, so the box uses an access key for this user, made
# by hand so its secret stays out of the state: aws iam create-access-key --user-name wgsltoy-mail
resource "aws_iam_user" "mail" {
  name = "wgsltoy-mail"
}

resource "aws_iam_user_policy" "mail" {
  name = "send-from-wgsltoy"
  user = aws_iam_user.mail.name
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "ses:SendEmail"
      Resource = aws_sesv2_email_identity.root.arn
    }]
  })
}
