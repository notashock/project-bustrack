# Postgres 17 + PostGIS for amd64 and arm64 (the official postgres image already has the PGDG apt repo).
FROM postgres:17-bookworm
RUN apt-get update \
 && apt-get install -y --no-install-recommends postgresql-17-postgis-3 \
 && rm -rf /var/lib/apt/lists/*
