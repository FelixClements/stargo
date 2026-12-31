// Package db holds the database migrations.
package db

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS
