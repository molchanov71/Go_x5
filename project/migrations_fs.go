package order_service

import "embed"

//go:embed migrations/*.sql
var MigrationsFS embed.FS
