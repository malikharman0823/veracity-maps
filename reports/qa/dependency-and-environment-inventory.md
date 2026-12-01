# Dependency and Environment Inventory

**Audited Branch:** `main`  
**Audited Commit:** `81e482737e7685be45a07ebaaa1199bc7dfadb1d`  
**OS / Architecture:** Microsoft Windows (`10.0.26300.0`, `amd64`)  

---

## 1. Core Runtime & Toolchain

| Component | Observed Version / Status | Source / Path |
|---|---|---|
| Go | `go1.27.2 windows/amd64` | `backend/go.mod` |
| Node.js | `v26.1.0` | `frontend/package.json` |
| Python (`.venv`) | `3.14.5` (`MSC v.1944 64 bit`) | `backend/.venv/Scripts/python.exe` |
| SQL Server | Microsoft SQL Server 2022 (`localhost:1433`) | `sqlcmd` / `.env` |
| `sqlcmd` | ODBC 17 CLI (`SQLCMD.EXE`) | `C:\Program Files\Microsoft SQL Server\Client SDK\ODBC\170\Tools\Binn\SQLCMD.EXE` |

---

## 2. Go Module Dependencies (`backend/go.mod`)

| Module | Version | Direct/Indirect | Purpose |
|---|---|---|---|
| `github.com/microsoft/go-mssqldb` | `v1.11.2` | Direct | SQL Server driver (`sqlserver`) |
| `github.com/resend/resend-go/v4` | `v4.12.0` | Direct | Transactional email API |
| `golang.org/x/crypto` | `v0.55.0` | Direct | bcrypt password hashing |
| `github.com/golang-sql/civil` | `v0.0.0-20220223132316-b832511892a9` | Indirect | SQL date/time helpers |
| `github.com/golang-sql/sqlexp` | `v0.1.0` | Indirect | SQL Server driver extensions |
| `github.com/google/uuid` | `v1.6.0` | Indirect | UUID generation |
| `github.com/shopspring/decimal` | `v1.4.0` | Indirect | Arbitrary-precision decimals |
| `golang.org/x/text` | `v0.41.0` | Indirect | Text encoding |

---

## 3. Python GIS & Imaging Bridge (`backend/.venv`)

| Package | Version | Status | Notes |
|---|---|---|---|
| `rasterio` (GDAL C library) | `1.5.2` (GDAL `3.12.2`) | Installed | Primary GDAL raster/GeoTIFF engine |
| `pyogrio` | `0.13.0` | Installed | OGR GeoPackage / GeoJSON / Shapefile I/O |
| `geopandas` | `1.2.0` | Installed | Vector spatial operations |
| `shapely` | `2.2.0` | Installed | GEOS geometry & topology engine |
| `contourpy` | `1.4.0` | Installed | Marching squares contour extraction |
| `numpy` | `2.5.5` | Installed | Numerical raster array operations |
| `Pillow` | `13.0.0` | Installed | PNG/JPEG/TIFF image handling |
| `opencv-python-headless` (`cv2`) | `5.1.0` | Installed | Computer vision / image classification |
| `onnxruntime` | `1.32.0` | Installed | AI inference (`realesr-general-x4v3.onnx`, `depth_anything_v2_vits.onnx`) |
| `whitebox` (`WhiteboxTools`) | `2.3.6` (`v2.4.0`) | Installed | Advanced terrain analysis CLI |
| Standalone `gdalinfo`/`gdaldem`/`ogr2ogr` CLI | — | **Not in PATH** | Handled via `rasterio` (GDAL `3.12.2`) & `pyogrio` |
| `richdem` | — | **Not Installed** | Optional; no Windows Python 3.14 wheel |
| `colmap` / `pycolmap` | — | **Not Installed** | Optional Mode C multi-image photogrammetry |

---

## 4. Frontend Dependencies (`frontend/package.json`)

- **UI / Build:** `react ^19.2.0`, `react-router-dom ^7.9.4`, `vite ^7.1.7`, `tailwindcss ^4.3.3`
- **Mapping:** `maplibre-gl ^6.12.0`
- **HTTP & Tables:** `axios ^1.12.2`, `@tanstack/react-table ^8.21.3`
- **E2E Testing:** `@playwright/test ^1.65.0`
