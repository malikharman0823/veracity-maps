# Runtime configuration

`LoadConfig()` reads environment settings and optional `.env` files.
`Validate()` requires positive `WorkspaceTTL` and `MaxUploadSizeBytes`.
SQL Server, accounts and email providers are not required in any environment.
The runtime configuration type has no SQL/SMTP/Resend fields and does not load
those settings. The obsolete SQL configuration-promotion CLI has been removed.
Legacy database regression tests configure their dedicated connection directly.

`WORKSPACE_TTL` defaults to `24h` and controls the idle cleanup threshold.
`SESSION_STORAGE_DIR` is the parent for an isolated temporary run directory.
`UPLOAD_DIR` and `PROCESSED_DIR` remain compatibility settings for old callers;
standalone startup derives both paths inside its temporary run directory.
`APP_PUBLIC_URL` and `ALLOWED_ORIGINS` configure trusted browser origins.
See the root README and `.env.example` for supported runtime settings.
