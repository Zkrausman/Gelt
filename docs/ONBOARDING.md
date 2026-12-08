---
type: guide
title: Gelt Developer Onboarding Guide
---

# Gelt Developer Onboarding Guide

Welcome to the Gelt Agentic Trading Suite! This guide will walk you through setting up Gelt on a fresh local machine, allowing you to start developing and contributing quickly.

## Prerequisites

Before cloning the repository, ensure your system meets the following requirements:

1. **Go:** [go.mod](../go.mod) declares Go 1.25.0; use Go 1.26.11 to match [Go CI](../.github/workflows/ci.yml).
   - Verify installation: `go version`.
2. **Git:** Verify installation with `git --version`.
3. **Operating system:** Current development and delivery acceptance are Linux-only; older platform support is not an acceptance claim. See [repository instructions](../AGENTS.md#owner-authorized-linux-only-delivery-scope-2026-10-13).
4. **V2:** Node.js 22 is used in [V2 CI](../.github/workflows/v2.yml). See the [V2 README](../v2/README.md) for its locked setup and offline checks.

## Step-by-step setup for offline Go CLI work

Cloning and obtaining dependencies may need network access; the offline
command checks below do not require a market-data or provider connection.

### 1. Clone the repository

```bash
git clone https://github.com/Zkrausman/Gelt.git
cd Gelt
```

Use the checkout root for the commands below.

### 2. Install dependencies

```bash
go mod download
go mod verify
```

### 3. Build the CLI and run standard tests

```bash
go build -o gelt.exe ./cmd/gelt
go test ./...
```

For a delivery rather than a local introduction, follow the exact-source checks
in the [repository instructions](../AGENTS.md).

### 4. Inspect the existing offline command help

```bash
./gelt.exe help offline
```

This lists supported supplied-CSV commands without opening an input file or
loading configuration. See the [root README's supplied-CSV section](../README.md#supplied-csv-offline-analysis)
for diagnostic interpretation and the [operator skill](../skills/gelt-operator/SKILL.md)
for the existing offline workflow. A help response is not verification of the
application's operational integrations.

No account or API configuration is needed for this offline introduction.
Integration testing and launching the operational dashboard are not part of
this verification; they require separate authorization. No provider, broker,
order or deployment operation is authorized by this guide.

## The `docs/specs/` System of Record

In the Gelt project, we maintain a strict **System of Record** for tasks, features, and significant changes within the `docs/specs/` directory.

When you are assigned a task (e.g., implementing a new feature or fixing a complex bug):

1. **Specification:** Before coding, a specification document (e.g., `TASK_001_Feature_Name.md`) may be created here to outline the requirements and architecture.
2. **Completion Report:** Upon finishing a task, you must generate a completion report detailing the changes made, the files updated, and the verification steps taken. This report is saved directly in the `docs/specs/` folder.

This process ensures clear documentation of all architectural decisions and project history, facilitating easier onboarding and code reviews for the entire team. Please review existing files in `docs/specs/` for formatting conventions.
