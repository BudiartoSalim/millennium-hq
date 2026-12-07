# Clean Architecture (the project's convention)

Code is split into layers and dependencies point inward. The gates enforce
the import rules; this guide is what they cannot check.

| Layer | Holds | May import |
|---|---|---|
| `domain` | Entities, value types, domain errors, business rules | nothing of the project |
| `application` | Ports (interfaces the core needs) and use cases | `domain` |
| `infrastructure` | Adapters that implement ports: databases, HTTP clients, files | `domain`, `application` |
| `interface` | Delivery: HTTP handlers, CLI, mapping errors to responses | `domain`, `application` |

- **Business rules live in `domain`**, not in handlers, SQL or adapters. If
  a rule would survive a change of database or framework, it belongs there.
- **Use cases orchestrate.** A use case loads what it needs through ports,
  calls the domain, and saves through ports.
- **Adapters adapt, without policy.** No business decisions in
  `infrastructure`; translate between the outside world and the core.
- **The interface layer only translates.**
