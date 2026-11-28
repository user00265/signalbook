# Signal Book

Signal Book is a multi-user amateur radio QSO logging application written in Go with a Svelte 5 web interface.

One binary runs in two roles:

- **frontend**: serves the web UI and `/api` for logging QSOs, managing logbooks and station locations, viewing maps and awards, and monitoring background tasks.
- **worker**: runs scheduled reference updates, ADIF imports and exports, and logbook service syncs in the background.

It supports PostgreSQL, MySQL 8+, and MariaDB 10.6+, with optional Redis or Valkey for shared queues, sessions, and leases across replicas.

## License

MIT. See [LICENSE](LICENSE).
