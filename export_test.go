package larakit

// RolesMigration lets tests without roles have their tables too, so that the database copy
// that PostgreSQL and MySQL tests share has them, whichever test builds it first.
var RolesMigration = rolesMigration
