provider "aws" {
  region = var.region
}

resource "aws_sqs_queue" "events" {
  name   = "events-queue"
  region = var.region
}

resource "aws_sns_topic" "alerts" {
  name   = "alerts-topic"
  region = var.region
}
