package larakit

import "go.laravel.com/db"

// RolesMigration lets tests without roles have their tables too, so that the database copy
// that PostgreSQL and MySQL tests share has them, whichever test builds it first.
var RolesMigration = rolesMigration

// RolesMigrations includes both role creation and tenant scoping migrations for shared test databases.
var RolesMigrations = []db.Migration{rolesMigration, rolesTenantMigration}

// RowValues reads one key of a repeater's rows.
var RowValues = rowValues
