"""
DEM Inspection & AI-Assisted DEM Classification.
Uses rasterio (GDAL) + numpy to inspect GeoTIFF / raster files without loading
entire huge rasters unnecessarily (windowed sampling for large files).
Never interprets RGB pixel brightness as elevation.
"""

import os
import math
import numpy as np
import rasterio
from rasterio.windows import Window


def _sample_raster_array(src, band_idx=1, max_dim=1024):
    """Reads either full band (if small) or strided/decimated window for fast inspection."""
    h, w = src.height, src.width
    scale = max(h / max_dim, w / max_dim, 1.0)
    out_h = max(1, int(round(h / scale)))
    out_w = max(1, int(round(w / scale)))
    data = src.read(
        band_idx,
        out_shape=(out_h, out_w),
        resampling=rasterio.enums.Resampling.nearest,
    ).astype(np.float64)
    nodata = src.nodata
    if nodata is not None and not (isinstance(nodata, float) and math.isnan(nodata)):
        mask = np.isclose(data, float(nodata)) | ~np.isfinite(data)
    else:
        mask = ~np.isfinite(data)
    return data, mask, out_w, out_h


def _detect_elevation_units(src):
    """Inspects raster tags, CRS vertical units, and band units."""
    units_attr = None
    try:
        if src.units and len(src.units) >= 1 and src.units[0]:
            units_attr = str(src.units[0]).strip()
    except Exception:
        pass
    tags = {}
    try:
        tags = {str(k).lower(): str(v) for k, v in (src.tags() or {}).items()}
        tags.update({str(k).lower(): str(v) for k, v in (src.tags(1) or {}).items()})
    except Exception:
        pass

    raw_unit = units_attr or tags.get("units") or tags.get("elevation_units") or tags.get("vertical_units") or ""
    low = raw_unit.lower()
    if any(k in low for k in ("foot", "feet", "ft", "us_survey_foot")):
        return "feet", raw_unit or "feet"
    if any(k in low for k in ("metre", "meter", "m")) or raw_unit == "m":
        return "meters", "meters"

    # Check CRS linear units if projected
    if src.crs and not src.crs.is_geographic:
        try:
            lu = (src.crs.linear_units or "").lower()
            if "foot" in lu or "ft" in lu:
                return "feet", lu
            if "met" in lu:
                return "meters", "meters"
        except Exception:
            pass
    return "meters", "assumed meters (unspecified)"


def inspect_dem(path):
    """
    Inspects a raster file and validates whether it is a genuine DEM/DTM/DSM.
    Returns structured metadata, elevation statistics, and strict validation flags.
    """
    if not path or not os.path.exists(path):
        return {"valid_dem": False, "error": f"Raster file not found: {path}"}

    ext = os.path.splitext(path)[1].lower()
    try:
        with rasterio.open(path) as src:
            driver = str(src.driver or "")
            count = int(src.count or 0)
            width = int(src.width or 0)
            height = int(src.height or 0)
            dtypes = [str(d) for d in (src.dtypes or [])]
            dtype = dtypes[0] if dtypes else "unknown"
            colorinterp = [str(ci.name if hasattr(ci, "name") else ci) for ci in (src.colorinterp or [])]
            has_crs = src.crs is not None
            crs_str = src.crs.to_string() if has_crs else ""
            is_geographic = bool(src.crs.is_geographic) if has_crs else False
            is_projected = bool(src.crs.is_projected) if has_crs else False
            res_x, res_y = (float(src.res[0]), float(src.res[1])) if src.res else (0.0, 0.0)
            bounds = [float(v) for v in src.bounds] if src.bounds else None
            nodata = float(src.nodata) if src.nodata is not None and np.isfinite(src.nodata) else None
            tags = {str(k).lower(): str(v) for k, v in (src.tags() or {}).items()}
            elev_units, elev_units_detail = _detect_elevation_units(src)

            # Reject ordinary RGB/RGBA imagery and non-elevation formats
            is_ordinary_image_ext = ext in (".png", ".jpg", ".jpeg", ".webp", ".bmp", ".gif")
            is_rgb_colorinterp = count >= 3 and any(c in colorinterp for c in ("red", "green", "blue"))
            is_uint8_multiband = count >= 3 and dtype == "uint8"
            is_geotiff = driver in ("GTiff", "COG")

            if is_ordinary_image_ext or not is_geotiff:
                return {
                    "valid_dem": False,
                    "classification": "Non-elevation raster",
                    "confidence": 0.98,
                    "error": f"Ordinary image/non-GeoTIFF raster ({driver or ext}) is not a valid elevation DEM. Upload a single-band GeoTIFF DEM/DTM.",
                    "driver": driver,
                    "width": width,
                    "height": height,
                    "band_count": count,
                    "dtype": dtype,
                    "crs": crs_str,
                }

            if is_rgb_colorinterp or is_uint8_multiband:
                return {
                    "valid_dem": False,
                    "classification": "Non-elevation raster",
                    "confidence": 0.96,
                    "error": f"Multi-band RGB/RGBA imagery ({count} bands, {dtype}, {colorinterp}) cannot be used as elevation data. Pixel brightness is not elevation.",
                    "driver": driver,
                    "width": width,
                    "height": height,
                    "band_count": count,
                    "dtype": dtype,
                    "crs": crs_str,
                }

            data, mask, _, _ = _sample_raster_array(src, 1)
            valid = data[~mask]
            total_px = int(data.size)
            valid_px = int(valid.size)
            nodata_ratio = float((total_px - valid_px) / max(total_px, 1))

            if valid_px == 0:
                return {
                    "valid_dem": False,
                    "classification": "Unknown raster",
                    "confidence": 0.95,
                    "error": "Raster contains no valid numeric elevation pixels (all values are NoData or NaN).",
                    "driver": driver,
                    "width": width,
                    "height": height,
                    "band_count": count,
                    "dtype": dtype,
                    "crs": crs_str,
                }

            min_elev = float(np.min(valid))
            max_elev = float(np.max(valid))
            mean_elev = float(np.mean(valid))
            std_elev = float(np.std(valid))
            relief = max_elev - min_elev

            # Reject uint8 single-band 0-255 flat/grayscale image if explicitly tagged as grayscale photo or zero variance
            if dtype == "uint8" and max_elev <= 255.0 and min_elev >= 0.0 and "elevation" not in " ".join(tags.values()).lower() and "dem" not in os.path.basename(path).lower() and "dtm" not in os.path.basename(path).lower():
                if count > 1 or relief == 0:
                    return {
                        "valid_dem": False,
                        "classification": "Non-elevation raster",
                        "confidence": 0.85,
                        "error": "Single-band 8-bit raster appears to be an uncalibrated grayscale image rather than elevation data.",
                        "driver": driver,
                        "width": width,
                        "height": height,
                        "band_count": count,
                        "dtype": dtype,
                        "crs": crs_str,
                    }

            # Compute approximate slope metrics in meters
            center_lat = 0.0
            if bounds and is_geographic:
                center_lat = 0.5 * (bounds[1] + bounds[3])
            elif bounds and has_crs:
                try:
                    from rasterio.warp import transform_bounds
                    wgs = transform_bounds(src.crs, "EPSG:4326", *bounds)
                    center_lat = 0.5 * (wgs[1] + wgs[3])
                except Exception:
                    center_lat = 0.0

            if is_geographic:
                cos_lat = max(math.cos(math.radians(center_lat)), 0.1)
                cell_m_x = abs(res_x) * 111320.0 * cos_lat
                cell_m_y = abs(res_y) * 111000.0
                auto_z_factor = round(1.0 / (111320.0 * cos_lat), 8)
            else:
                unit_scale = 0.3048 if elev_units == "feet" else 1.0
                cell_m_x = max(abs(res_x) * unit_scale, 1e-6)
                cell_m_y = max(abs(res_y) * unit_scale, 1e-6)
                auto_z_factor = 0.3048 if (elev_units == "feet" and is_projected) else 1.0

            filled = np.where(mask, mean_elev, data)
            gy, gx = np.gradient(filled, cell_m_y, cell_m_x)
            slope_deg = np.degrees(np.arctan(np.hypot(gx, gy)))
            valid_slopes = slope_deg[~mask]
            slope_mean = float(np.mean(valid_slopes)) if valid_slopes.size else 0.0
            slope_p90 = float(np.percentile(valid_slopes, 90)) if valid_slopes.size else 0.0
            slope_max = float(np.max(valid_slopes)) if valid_slopes.size else 0.0

            # AI DEM Classification (DEM vs DTM vs DSM vs Unknown)
            fname_low = os.path.basename(path).lower()
            meta_blob = " ".join(list(tags.keys()) + list(tags.values())).lower() + " " + fname_low
            dem_class = "DEM"
            confidence = 0.86
            evidence = [
                f"Single-band {dtype} GeoTIFF ({width}x{height})",
                f"Elevation range {min_elev:.2f} to {max_elev:.2f} {elev_units} (relief {relief:.2f})",
            ]
            if "dtm" in meta_blob or "bare_earth" in meta_blob or "terrain" in meta_blob:
                dem_class = "DTM"
                confidence = 0.92
                evidence.append("Metadata/filename indicates bare-earth Digital Terrain Model (DTM)")
            elif "dsm" in meta_blob or "surface" in meta_blob or "canopy" in meta_blob:
                dem_class = "DSM"
                confidence = 0.90
                evidence.append("Metadata/filename indicates Digital Surface Model (DSM)")
            elif dtype in ("float32", "float64", "int16", "int32"):
                dem_class = "DEM"
                confidence = 0.88
                evidence.append(f"Numeric elevation dtype ({dtype}) suitable for terrain modeling")

            # Terrain Classification
            if slope_p90 < 2.0 and relief < 15.0:
                terrain_class = "Flat"
            elif slope_p90 < 7.0 and relief < 100.0:
                terrain_class = "Lowland"
            elif slope_p90 < 18.0 and relief < 500.0:
                terrain_class = "Hilly"
            elif slope_p90 < 32.0:
                terrain_class = "Mountainous"
            else:
                terrain_class = "Steep terrain"

            return {
                "valid_dem": True,
                "classification": dem_class,
                "terrain_classification": terrain_class,
                "confidence": confidence,
                "evidence": evidence,
                "driver": driver,
                "width": width,
                "height": height,
                "band_count": count,
                "dtype": dtype,
                "crs": crs_str,
                "has_crs": has_crs,
                "is_geographic": is_geographic,
                "is_projected": is_projected,
                "resolution": [res_x, res_y],
                "resolution_meters": [round(cell_m_x, 3), round(cell_m_y, 3)],
                "bounds": bounds,
                "nodata": nodata,
                "nodata_ratio": round(nodata_ratio, 4),
                "elevation_units": elev_units,
                "elevation_units_detail": elev_units_detail,
                "recommended_z_factor": auto_z_factor,
                "statistics": {
                    "min": round(min_elev, 4),
                    "max": round(max_elev, 4),
                    "mean": round(mean_elev, 4),
                    "std": round(std_elev, 4),
                    "relief": round(relief, 4),
                    "slope_mean_deg": round(slope_mean, 2),
                    "slope_p90_deg": round(slope_p90, 2),
                    "slope_max_deg": round(slope_max, 2),
                    "valid_pixels": valid_px,
                    "total_pixels": total_px,
                },
            }
    except Exception as exc:
        return {"valid_dem": False, "classification": "Unknown raster", "error": str(exc)}


def _find_world_file(path):
    """Checks for companion ESRI world file (.pgw, .jgw, .wld, .tfw, etc.)."""
    base, ext = os.path.splitext(path)
    ext_low = ext.lower()
    candidates = []
    if ext_low == ".png":
        candidates.extend([base + ".pgw", base + ".pngw"])
    elif ext_low in (".jpg", ".jpeg"):
        candidates.extend([base + ".jgw", base + ".jpgw", base + ".jpegw"])
    elif ext_low in (".tif", ".tiff"):
        candidates.extend([base + ".tfw", base + ".tifw"])
    candidates.append(base + ".wld")
    for c in candidates:
        if os.path.isfile(c):
            return c
    return None


def _classify_image_content(rgb_u8):
    """
    Classifies a 3-channel uint8 RGB image into:
      floor_plan, topographic_map, terrain_imagery, aerial_imagery, satellite_imagery
    using deterministic OpenCV computer-vision features (never fabricates elevation).
    """
    import cv2

    h, w = rgb_u8.shape[:2]
    scale = min(1.0, 384.0 / max(h, w, 1))
    if scale < 1.0:
        small = cv2.resize(rgb_u8, (max(8, int(w * scale)), max(8, int(h * scale))), interpolation=cv2.INTER_AREA)
    else:
        small = rgb_u8

    gray = cv2.cvtColor(small, cv2.COLOR_RGB2GRAY)
    hsv = cv2.cvtColor(small, cv2.COLOR_RGB2HSV)

    # White background ratio & quantized color count
    white_ratio = float(np.mean(gray > 235))
    dark_ratio = float(np.mean(gray < 45))
    sat_mean = float(np.mean(hsv[:, :, 1])) / 255.0
    green_ratio = float(np.mean((hsv[:, :, 0] >= 30) & (hsv[:, :, 0] <= 90) & (hsv[:, :, 1] > 40)))

    edges = cv2.Canny(gray, 60, 160)
    edge_density = float(np.mean(edges > 0))

    # Axis-aligned line ratio via Sobel orientation
    gx = cv2.Sobel(gray, cv2.CV_32F, 1, 0, ksize=3)
    gy = cv2.Sobel(gray, cv2.CV_32F, 0, 1, ksize=3)
    mag = np.hypot(gx, gy)
    strong = mag > np.percentile(mag, 85)
    if np.any(strong):
        ang = np.abs(np.degrees(np.arctan2(gy[strong], gx[strong]))) % 90.0
        ortho_ratio = float(np.mean((ang < 8.0) | (ang > 82.0)))
    else:
        ortho_ratio = 0.0

    # Local texture entropy proxy (std of Laplacian)
    lap_std = float(np.std(cv2.Laplacian(gray, cv2.CV_32F)))

    if white_ratio > 0.55 and ortho_ratio > 0.50 and sat_mean < 0.18:
        return "floor_plan", "White background with orthogonal linework suggests a CAD/architectural floor plan (unsuitable for terrain elevation)."
    if white_ratio > 0.35 and edge_density > 0.08 and sat_mean > 0.12:
        return "topographic_map", "High-contrast linework on light background suggests a cartographic/topographic map scan rather than raw terrain."
    if sat_mean < 0.08 and lap_std < 35.0:
        return "terrain_imagery", "Low-saturation continuous tone suggests shaded/terrain relief imagery."
    if green_ratio > 0.18 or sat_mean > 0.18:
        return "satellite_imagery", "Natural color spectral distribution suggests satellite/aerial Earth observation imagery."
    return "aerial_imagery", "Continuous-tone natural imagery suitable for relative monocular depth estimation."


def inspect_image_source(path, bounds=None, crs=None, associated_dem_path=None, overlapping_count=1):
    """
    Inspects any PNG, JPG, JPEG, or GeoTIFF raster layer from the Map Layers panel.
    Classifies input into A/B/C/D and detects content type & elevation availability.
    """
    if not path or not os.path.exists(path):
        return {"success": False, "error": f"Image file not found: {path}"}

    ext = os.path.splitext(path)[1].lower()
    world_file = _find_world_file(path)

    # Check if the file itself is a valid GeoTIFF DEM
    dem_info = inspect_dem(path) if ext in (".tif", ".tiff") else {"valid_dem": False}
    assoc_dem_info = inspect_dem(associated_dem_path) if associated_dem_path and os.path.exists(associated_dem_path) else {"valid_dem": False}

    with rasterio.open(path) as src:
        driver = str(src.driver or ext.lstrip(".").upper())
        width = int(src.width or 0)
        height = int(src.height or 0)
        count = int(src.count or 0)
        dtypes = [str(d) for d in (src.dtypes or [])]
        dtype = dtypes[0] if dtypes else "uint8"
        file_crs = src.crs.to_string() if src.crs else ""
        file_bounds = [float(v) for v in src.bounds] if (src.crs or world_file) and src.bounds else None
        res = [float(src.res[0]), float(src.res[1])] if src.res else [1.0, 1.0]

        nodata_ratio = 0.0
        if count >= 4:
            alpha = src.read(4)
            nodata_ratio = float(np.mean(alpha == 0))
        elif src.nodata is not None:
            b1 = src.read(1)
            nodata_ratio = float(np.mean(np.isclose(b1, float(src.nodata))))

        # Read RGB sample for content classification
        if count >= 3:
            r = src.read(1, out_shape=(min(512, height), min(512, width)))
            g = src.read(2, out_shape=(min(512, height), min(512, width)))
            b = src.read(3, out_shape=(min(512, height), min(512, width)))
            rgb = np.stack([r, g, b], axis=-1).astype(np.uint8)
        else:
            g1 = src.read(1, out_shape=(min(512, height), min(512, width)))
            g_u8 = np.clip(g1, 0, 255).astype(np.uint8) if g1.max() <= 255 else ((g1 - g1.min()) / max(float(g1.max() - g1.min()), 1e-6) * 255.0).astype(np.uint8)
            rgb = np.stack([g_u8, g_u8, g_u8], axis=-1)

    content_type, content_note = _classify_image_content(rgb)
    effective_crs = str(crs or file_crs or "").strip()
    effective_bounds = bounds if (isinstance(bounds, list) and len(bounds) == 4) else file_bounds
    is_georeferenced = bool(effective_bounds and len(effective_bounds) == 4) or bool(world_file) or bool(file_crs)

    has_assoc_dem = bool(dem_info.get("valid_dem") or assoc_dem_info.get("valid_dem"))

    if has_assoc_dem:
        input_class = "A"
        input_class_label = "A: Image with associated elevation dataset"
        recommended_mode = "accurate"
        limitations = [
            "Accurate terrain metrics depend on the resolution and vertical accuracy of the associated DEM."
        ]
    elif int(overlapping_count or 1) >= 2:
        input_class = "D"
        input_class_label = "D: Multiple overlapping aerial images"
        recommended_mode = "multi_image"
        limitations = [
            "Photogrammetric reconstruction requires COLMAP/camera overlap; if COLMAP is unavailable, falls back only when user selects AI-Assisted mode."
        ]
    elif is_georeferenced:
        input_class = "B"
        input_class_label = "B: Georeferenced image without elevation information"
        recommended_mode = "ai_assisted"
        limitations = [
            "No associated DEM/DTM found. AI depth estimation (Depth Anything V2) produces APPROXIMATE / RELATIVE ELEVATION, not calibrated meters above sea level."
        ]
    else:
        input_class = "C"
        input_class_label = "C: Non-georeferenced image"
        recommended_mode = "ai_assisted"
        limitations = [
            "Image is not georeferenced and has no elevation data. Outputs use pixel/local coordinates and APPROXIMATE / RELATIVE ELEVATION."
        ]

    if content_type in ("floor_plan", "topographic_map"):
        limitations.append(content_note)

    return {
        "success": True,
        "driver": driver,
        "width": width,
        "height": height,
        "band_count": count,
        "dtype": dtype,
        "has_world_file": bool(world_file),
        "world_file": os.path.basename(world_file) if world_file else "",
        "is_georeferenced": is_georeferenced,
        "crs": effective_crs or ("EPSG:4326" if is_georeferenced else ""),
        "bounds": effective_bounds,
        "resolution": res,
        "nodata_ratio": round(nodata_ratio, 4),
        "content_type": content_type,
        "content_note": content_note,
        "input_class": input_class,
        "input_class_label": input_class_label,
        "has_associated_elevation": has_assoc_dem,
        "recommended_mode": recommended_mode,
        "dem_info": dem_info if dem_info.get("valid_dem") else (assoc_dem_info if assoc_dem_info.get("valid_dem") else None),
        "limitations": limitations,
    }

