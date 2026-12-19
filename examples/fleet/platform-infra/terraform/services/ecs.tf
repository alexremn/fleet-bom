resource "aws_cloudwatch_log_group" "notifications" {
  name              = "/ecs/notifications"
  retention_in_days = 30
}

resource "aws_ecs_task_definition" "notifications" {
  family                   = "notifications"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 512
  memory                   = 1024
  execution_role_arn       = var.ecs_execution_role_arn

  # The code is mounted from EFS, so both containers run a stock image.
  container_definitions = jsonencode([
    {
      name        = "worker"
      image       = "node:26.9.0-slim"
      essential   = true
      command     = ["node", "/srv/worker.js"]
      mountPoints = [{ sourceVolume = "code", containerPath = "/srv", readOnly = true }]
      logConfiguration = {
        logDriver = "awslogs"
        options = {
          awslogs-group         = aws_cloudwatch_log_group.notifications.name
          awslogs-region        = "eu-west-1"
          awslogs-stream-prefix = "worker"
        }
      }
    },
    {
      name        = "healthcheck"
      image       = "public.ecr.aws/docker/library/node:24-alpine"
      essential   = false
      command     = ["node", "/srv/healthcheck.js"]
      mountPoints = [{ sourceVolume = "code", containerPath = "/srv", readOnly = true }]
    }
  ])

  volume {
    name = "code"

    efs_volume_configuration {
      file_system_id     = var.code_file_system_id
      transit_encryption = "ENABLED"
    }
  }
}
