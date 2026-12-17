# Contributing to CheckRKNTools

Thank you for your interest in contributing to CheckRKNTools!

CheckRKNTools is a source-available distributed network measurement and diagnostics platform. It helps investigate connectivity anomalies, network filtering, DPI interference, and differences between network vantage points.

The project is under active development. Contributions in software engineering, network measurement, testing, documentation, infrastructure, and research are welcome.

## Project Goals

The project aims to:

- Perform reproducible network measurements from multiple independent networks.
- Detect and investigate connectivity anomalies and possible network interference.
- Compare observations from different network vantage points.
- Preserve raw measurement observations separately from derived verdicts.
- Provide reliable distributed scanning through a central server and remote agents.
- Make measurement results transparent and suitable for further analysis.

A single failed connection is not sufficient evidence of intentional blocking. We value reproducibility, careful interpretation, and technically defensible conclusions.

## Ways to Contribute

You do not need to be an experienced Go developer to contribute.

### Software Development

Areas where contributions are particularly useful:

- Go backend and API development.
- Agent reliability and job execution.
- Network diagnostics and protocol measurements.
- PostgreSQL and TimescaleDB integration.
- Distributed scheduling and fault tolerance.
- Data processing and analytics.
- Monitoring, deployment, and infrastructure automation.

### Network Research

We welcome contributions related to:

- TCP, TLS, HTTP, DNS, UDP, and QUIC measurements.
- Network interference detection methodologies.
- False-positive reduction.
- Measurement reproducibility.
- Comparison of observations across independent networks.
- Documentation of protocol behavior and limitations.

### Testing and Documentation

You can also help by:

- Testing the software on different Linux distributions.
- Testing agents behind different network configurations.
- Reporting reproducible bugs.
- Improving installation and deployment documentation.
- Writing integration tests.
- Reviewing architecture and measurement methodology.

## Development Environment

### Requirements

- Go version specified in `go.mod`.
- Git.
- PostgreSQL with TimescaleDB for database-backed functionality.
- Docker and Docker Compose for the deployment stack and integration testing.

### Clone the Repository

```bash
git clone https://github.com/Trytonottry/CheckRKNTools.git
cd CheckRKNTools
```

### Verify the Go Environment

```bash
go version
go mod download
go mod verify
```

### Run Tests

```bash
go test ./...
```

For race detection:

```bash
go test -race ./...
```

Run static analysis:

```bash
go vet ./...
```

Format Go source files:

```bash
gofmt -w path/to/changed.go
```

Some integration and end-to-end tests require PostgreSQL/TimescaleDB and additional services. Refer to the GitHub Actions workflows and the `scripts/` directory for the authoritative CI test setup.

Before submitting a pull request, make sure the relevant tests pass.

## Architecture Overview

The main components are:

| Component | Description |
|---|---|
| `server/` | Control Plane, HTTP API, agent registry, job queue, scheduler, and metrics |
| `agent/` | Remote agent, job execution, heartbeat, and result delivery |
| `ip_checker.go` | Core network scanner |
| `diagnose.go` | Network diagnostics |
| `bot/` | Telegram bot |
| `pkg/db/` | Database access and migrations |
| `pkg/models/` | Data models |
| `deploy/` | Deployment configuration, monitoring, and service definitions |
| `scripts/` | Integration and end-to-end tests |
| `docs/` | Architecture documentation and implementation plans |

The server distributes jobs to agents. Each active agent independently processes the assigned target set. Results are delivered to the server and stored in PostgreSQL/TimescaleDB.

Agents initiate outbound connections to the server. They do not require publicly accessible inbound ports.

Read the existing documentation before making architectural changes.

## Contribution Workflow

### 1. Find or Discuss an Issue

Before starting significant work:

1. Search existing Issues and Pull Requests.
2. Check the project roadmap and implementation plan.
3. For substantial changes, open an Issue first.
4. Describe the problem and proposed solution.
5. Wait for feedback before investing significant effort.

For small documentation corrections and isolated bug fixes, you can submit a pull request directly.

### 2. Create a Branch

Use descriptive branch names:

```text
feat/dns-measurements
fix/agent-retry-handling
docs/agent-deployment
test/scanner-timeouts
```

Do not work directly on `master`.

### 3. Make Focused Changes

Please keep pull requests focused.

- Avoid unrelated refactoring.
- Avoid introducing unnecessary dependencies.
- Preserve backward compatibility where practical.
- Add tests for new functionality.
- Update documentation when behavior changes.
- Explain architectural trade-offs for substantial changes.

### 4. Submit a Pull Request

A good pull request should include:

- A clear description of the problem.
- The proposed solution.
- Relevant test results.
- Documentation updates, if applicable.
- Known limitations or compatibility considerations.

For larger changes, link the related Issue.

## Engineering Principles

The following principles guide the project:

### Measurement Integrity

- Preserve raw observations separately from derived verdicts.
- Do not interpret timeouts as confirmed blocking.
- Avoid conclusions based on a single vantage point.
- Document measurement assumptions and methodology.
- Make results reproducible whenever possible.

### Reliability

- Prefer explicit retry and recovery mechanisms.
- Preserve unfinished work where possible.
- Keep agent execution recoverable after interruptions.
- Maintain idempotent result processing.
- Avoid unnecessary distributed infrastructure dependencies.

### Security

- Do not introduce hardcoded credentials or secrets.
- Do not weaken authentication or authorization.
- Validate external input.
- Avoid unsafe shell execution.
- Document new network-facing functionality and its security implications.

## Responsible Use

CheckRKNTools is intended for network diagnostics, research, and measurement.

Contributors must:

- Only perform measurements against systems and networks they are authorized to test.
- Respect network owners and applicable laws.
- Avoid excessive traffic and disruptive testing.
- Never submit private targets or sensitive network data without authorization.
- Clearly document the limitations of measurement results.

Do not use the project to attack, disrupt, or gain unauthorized access to third-party systems.

## Communication

For questions, design discussions, feature proposals, and general feedback, use GitHub Issues or Discussions.

When opening an Issue, provide:

- Relevant environment information.
- Steps to reproduce the problem.
- Expected behavior.
- Actual behavior.
- Relevant logs with credentials and sensitive data removed.

Technical discussions and constructive criticism are welcome.

## Current Areas of Interest

The project is actively interested in contributions involving:

- DNS, UDP, and QUIC measurement modules.
- Improved network interference classification.
- Agent process lifecycle and recovery.
- Cross-network comparison and analytics.
- Database performance and retention.
- Deployment and operational documentation.
- Test coverage and reproducible E2E scenarios.

Check the project roadmap and open Issues for current priorities.

## License

CheckRKNTools is source-available under the PolyForm Noncommercial License 1.0.0. Commercial use is not permitted without a separate written commercial license from the copyright holder. The license contains specific permitted-use categories for certain noncommercial organizations; read the full [LICENSE](LICENSE) before using or contributing. This is not an OSI-approved open-source license.

By submitting a contribution, you confirm that you have the right to contribute it and agree to license that contribution under the project's PolyForm Noncommercial License 1.0.0. You retain copyright in your contribution. If you cannot agree to these terms, do not submit the contribution. The project maintainer may offer separate commercial licenses only for material for which the maintainer holds sufficient licensing rights.

Thank you for helping improve CheckRKNTools!
