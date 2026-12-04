# How to Install — Veracity Maps CLI

This guide explains how to build and install the `veracity-maps` Go CLI from the `url-to-tile` branch.

---

## Prerequisites

- **Git**
- **Go 1.27+** (or compatible Go toolchain matching `backend/go.mod`)

Verify Go is installed:

```powershell
go version
```

---

## 1. Clone the Repository (`url-to-tile` branch)

```powershell
git clone -b url-to-tile https://github.com/malikharman0823/veracity-maps.git
cd veracity-maps
```

---

## 2. Build the CLI Binary

### Windows (PowerShell)

```powershell
cd backend
go build -o veracity-maps.exe ./cmd/veracity-maps
```

Optional: install it into your Go `bin` directory (`$env:GOPATH\bin` or `$env:USERPROFILE\go\bin`) so `veracity-maps` is available globally:

```powershell
go install ./cmd/veracity-maps
```

### macOS / Linux

```bash
cd backend
go build -o veracity-maps ./cmd/veracity-maps
```

Or install globally:

```bash
go install ./cmd/veracity-maps
```

---

## 3. Verify Installation

Run the help command:

```powershell
.\veracity-maps.exe --help
```

(Or `veracity-maps --help` if installed on your `PATH`.)

Expected output:

```text
Veracity Maps CLI

Usage:
  veracity-maps <command> [subcommand] [flags]

Commands:
  tiles     Analyze, test, import, preview, and export tile layers as .xtramapcache
```

---

## 4. Run Without Building (Optional)

You can also run the CLI directly from `backend/` using `go run`:

```powershell
cd backend
go run ./cmd/veracity-maps tiles import
```

---

## 5. Run Tests

To verify everything works locally:

```powershell
cd backend
go test -v ./...
```
