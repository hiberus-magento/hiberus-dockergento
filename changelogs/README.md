# Changelogs

This directory contains version changelogs for Hiberus Dockergento.

## Format

Each changelog file follows the naming convention: `vX.Y.Z.md`

Changelogs include:
- 🚀 New Features
- 🐛 Bug Fixes
- 🔧 Improvements
- 📚 Technical Improvements
- 🔄 Backward Compatibility notes
- 🙏 Contributors

## Versions

- [v2.1.2](v2.1.2.md) - 2026-12-23 - `hm composer` names the security advisories that blocked the dependencies and the command that accepts them
- [v2.1.1](v2.1.1.md) - 2026-12-23 - `hm create-project` finishes again: composer.json is no longer copied out of its bind mount
- [v2.1.0](v2.1.0.md) - 2026-12-09 - Docker CLI v29, Compose v5 and the Moby client SDK underneath; no known vulnerabilities
- [v2.0.1](v2.0.1.md) - 2026-12-09 - Security update: built with Go 1.26 and patched dependencies
- [v2.0.0](v2.0.0.md) - 2026-12-09 - The tool stops being a shell script: a Go binary that speaks to Docker through the SDK
- [v1.7.0](v1.7.0.md) - not released, folded into 2.0.0 - Global proxy, worktree environments, MCP, database templates and agent tooling
- [v1.6.0](v1.6.0.md) - not released, folded into 2.0.0 - Derived project names, named database copies, mail catcher choice and a first-day admin
- [v1.5.1](v1.5.1.md) - 2026-09-10 - One `/etc/hosts` entry per address family, so the domain works in Firefox
- [v1.5.0](v1.5.0.md) - 2026-09-08 - Machine readable output, describe/list/doctor, worktree safety, 14x faster help and terminal manners
- [v1.4.5](v1.4.5.md) - 2026-08-19 - Non-interactive `hm mysql`, OpenSearch 3 JVM flag and project-scoped container lookups
- [v1.4.4](v1.4.4.md) - 2026-07-29 - Deployer PHP 8.3, MariaDB 12.3, RabbitMQ 4.3 and Nginx 1.30 images
- [v1.3.0](v1.3.0.md) - 2026-04-02 - Magento 2.4.8 support, security patch backfill, data-driven image config
- [v1.2.0](v1.2.0.md) - 2026-04-01 - AI Tools Management System
- [v1.1.0](v1.1.0.md) - 2026-03-31 - Magento 2.4.7 & Docker Compose v2 support

## Semantic Versioning

We follow [Semantic Versioning](https://semver.org/):
- **MAJOR** (X.0.0): Breaking changes
- **MINOR** (1.X.0): New features, backward compatible
- **PATCH** (1.0.X): Bug fixes, backward compatible
