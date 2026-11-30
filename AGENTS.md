# Database models

- Every new database model must have a `uint` auto-incrementing primary key, a unique, required `IdExternal` UUID with PostgreSQL `DEFAULT gen_random_uuid()`, and a nullable `DeletedAt` field of type `gorm.DeletedAt`.
- Expose `IdExternal` as the public ID. Keep the primary key internal.
