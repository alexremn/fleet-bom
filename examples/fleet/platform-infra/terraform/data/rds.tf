resource "aws_rds_cluster" "ledger" {
  cluster_identifier = "acme-ledger"
  engine             = "aurora-postgresql"
  engine_version     = "15.4"
  database_name      = "ledger"

  master_username             = "ledger_admin"
  manage_master_user_password = true

  db_subnet_group_name   = var.db_subnet_group_name
  vpc_security_group_ids = var.vpc_security_group_ids

  storage_encrypted         = true
  backup_retention_period   = 14
  deletion_protection       = true
  final_snapshot_identifier = "acme-ledger-final"
}

resource "aws_rds_cluster_instance" "ledger" {
  count = 2

  identifier         = "acme-ledger-${count.index}"
  cluster_identifier = aws_rds_cluster.ledger.id
  engine             = aws_rds_cluster.ledger.engine
  instance_class     = "db.r7g.large"
}
