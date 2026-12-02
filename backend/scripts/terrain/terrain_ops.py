"""
Unified Terrain Processing CLI for Veracity Maps.
Supports:
  - engines: report GDAL (via rasterio/pyogrio), WhiteboxTools, and optional RichDEM status
  - inspect: DEM validation, classification, statistics, and quality assessment
  - recommend: AI parameter recommendations for hillshade and contours
  - hillshade: GDAL (Horn, Multidirectional, Zevenbergen-Thorne), WhiteboxTools, or RichDEM
  - contours: GDAL (contourpy + pyogrio GPKG/GeoJSON) or WhiteboxTools
  - derivative: Slope / Aspect via GDAL, WhiteboxTools, or optional RichDEM
"""

import json
import math
import os
import sys
import tempfile
import warnings

warnings.filterwarnings("ignore")

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
if SCRIPT_DIR not in sys.path:
    sys.path.insert(0, SCRIPT_DIR)

import numpy as np
import rasterio
from rasterio.enums import Resampling
from rasterio.features import shapes as rio_shapes
from rasterio.warp import transform_bounds, transform_geom
from PIL import Image
import contourpy
import geopandas as gpd
from shapely.geometry import LineString, mapping, shape as shapely_shape

from dem_analysis import inspect_dem, inspect_image_source
from depth_reconstruction import check_reconstruction_engines, reconstruct_elevation_surface
from terrain_quality import assess_terrain_quality
from terrain_recommendation import recommend_terrain_parameters

try:
    import whitebox
    HAS_WHITEBOX = True
except Exception:
    whitebox = None
    HAS_WHITEBOX = False

try:
    import richdem as rd
    HAS_RICHDEM = True
except Exception:
    rd = None
    HAS_RICHDEM = False


def cmd_engines(_payload):
    rec_engines = check_reconstruction_engines()
    return {
        "success": True,
        "engines": {
            "gdal": {
                "available": True,
                "version": getattr(rasterio, "__gdal_version__", "3.x"),
                "role": "default",
                "operations": ["hillshade", "contours", "slope", "aspect", "inspect"],
            },
            "whitebox": {
                "available": HAS_WHITEBOX,
                "version": "2.4.0" if HAS_WHITEBOX else "",
                "role": "advanced",
                "operations": ["hillshade", "multidirectional_hillshade", "contours", "slope", "aspect"],
            },
            "richdem": {
                "available": HAS_RICHDEM,
                "version": getattr(rd, "__version__", "") if HAS_RICHDEM else "",
                "role": "supplementary_optional",
                "operations": ["slope", "aspect", "curvature"],
                "note": "" if HAS_RICHDEM else "RichDEM is optional and not installed in this Python 3.14 Windows environment.",
            },
            "depth_anything_v2": rec_engines.get("depth_anything_v2"),
            "colmap": rec_engines.get("colmap"),
        },
    }


def cmd_inspect_layer(payload):
    src_path = payload.get("raster_path", "")
    bounds = payload.get("bounds")
    crs = payload.get("crs")
    assoc_dem_path = payload.get("elevation_dataset_path") or ""
    overlapping_count = int(payload.get("overlapping_count", 1) or 1)
    return inspect_image_source(
        src_path,
        bounds=bounds,
        crs=crs,
        associated_dem_path=assoc_dem_path,
        overlapping_count=overlapping_count,
    )


def cmd_reconstruct(payload):
    return reconstruct_elevation_surface(payload)


def cmd_inspect(payload):
    src_path = payload.get("raster_path", "")
    info = inspect_dem(src_path)
    quality = assess_terrain_quality(src_path, info)
    rec = recommend_terrain_parameters(src_path, info) if info.get("valid_dem") else None
    return {
        "success": True,
        "inspection": info,
        "quality": quality,
        "recommendations": rec,
    }


def cmd_recommend(payload):
    src_path = payload.get("raster_path", "")
    info = inspect_dem(src_path)
    if not info.get("valid_dem"):
        return {"success": False, "error": info.get("error", "Invalid DEM raster"), "inspection": info}
    quality = assess_terrain_quality(src_path, info)
    rec = recommend_terrain_parameters(src_path, info)
    return {
        "success": True,
        "inspection": info,
        "quality": quality,
        "recommendations": rec,
    }


def _compute_gradients(elev, dx, dy, algorithm="horn", compute_edges=True):
    """Computes dz/dx and dz/dy using Horn (1981) or Zevenbergen-Thorne (1987)."""
    if compute_edges:
        padded = np.pad(elev, 1, mode="edge")
    else:
        padded = np.pad(elev, 1, mode="constant", constant_values=np.nan)

    z1 = padded[:-2, :-2]
    z2 = padded[:-2, 1:-1]
    z3 = padded[:-2, 2:]
    z4 = padded[1:-1, :-2]
    z6 = padded[1:-1, 2:]
    z7 = padded[2:, :-2]
    z8 = padded[2:, 1:-1]
    z9 = padded[2:, 2:]

    if algorithm == "zevenbergen_thorne":
        dzdx = (z6 - z4) / (2.0 * dx)
        dzdy = (z2 - z8) / (2.0 * dy)
    else:
        # Horn's 3x3 weighted kernel (GDAL default)
        dzdx = ((z3 + 2.0 * z6 + z9) - (z1 + 2.0 * z4 + z7)) / (8.0 * dx)
        dzdy = ((z1 + 2.0 * z2 + z3) - (z7 + 2.0 * z8 + z9)) / (8.0 * dy)
    return dzdx, dzdy


def _hillshade_from_gradients(dzdx, dzdy, azimuth_deg, altitude_deg, z_factor):
    gx = dzdx * z_factor
    gy = dzdy * z_factor
    slope_rad = np.arctan(np.hypot(gx, gy))
    aspect_rad = np.arctan2(gy, -gx)
    aspect_rad = np.where(aspect_rad < 0.0, aspect_rad + 2.0 * math.pi, aspect_rad)

    zenith_rad = math.radians(90.0 - altitude_deg)
    az_math = (360.0 - azimuth_deg + 90.0) % 360.0
    az_rad = math.radians(az_math)

    hs = 255.0 * (
        math.cos(zenith_rad) * np.cos(slope_rad)
        + math.sin(zenith_rad) * np.sin(slope_rad) * np.cos(az_rad - aspect_rad)
    )
    return np.clip(hs, 0.0, 255.0)


def _apply_viz_and_save_png(hs_arr, mask, out_png, brightness=0.0, contrast=1.0, transparent_nodata=True):
    """Applies brightness/contrast visualization and writes RGBA PNG with transparent NoData."""
    arr = hs_arr.astype(np.float64)
    if contrast != 1.0 or brightness != 0.0:
        arr = (arr - 127.5) * contrast + 127.5 + (brightness * 255.0)
    u8 = np.clip(np.rint(np.nan_to_num(arr, nan=0.0)), 0, 255).astype(np.uint8)
    alpha = np.where(mask, 0 if transparent_nodata else 255, 255).astype(np.uint8)
    rgba = np.stack([u8, u8, u8, alpha], axis=-1)
    os.makedirs(os.path.dirname(os.path.abspath(out_png)), exist_ok=True)
    Image.fromarray(rgba, mode="RGBA").save(out_png, format="PNG")


def _wgs84_bounds(src):
    if not src.bounds:
        return None
    if src.crs:
        try:
            b = transform_bounds(src.crs, "EPSG:4326", *src.bounds)
            return [float(b[0]), float(b[1]), float(b[2]), float(b[3])]
        except Exception:
            pass
    return [float(v) for v in src.bounds]


def cmd_hillshade(payload):
    src_path = payload.get("raster_path", "")
    out_tif = payload.get("output_geotiff_path", "")
    out_png = payload.get("output_png_path", "")
    engine = str(payload.get("engine", "gdal")).lower().strip()
    algorithm = str(payload.get("algorithm", "horn")).lower().strip()
    azimuth = float(payload.get("azimuth", 315.0))
    altitude = float(payload.get("altitude", 45.0))
    z_factor = float(payload.get("z_factor", 1.0))
    scale = float(payload.get("scale", 1.0))
    multidirectional = bool(payload.get("multidirectional", False)) or algorithm == "multidirectional"
    compute_edges = payload.get("compute_edges", True)
    if isinstance(compute_edges, str):
        compute_edges = compute_edges.lower() != "false"
    output_res = float(payload.get("output_resolution", 0.0) or 0.0)
    brightness = float(payload.get("brightness", 0.0) or 0.0)
    contrast = float(payload.get("contrast", 1.0) or 1.0)
    transparent_nodata = bool(payload.get("transparent_nodata", True))

    info = inspect_dem(src_path)
    if not info.get("valid_dem"):
        return {"success": False, "error": info.get("error", "Invalid DEM raster"), "inspection": info}

    # Account for horizontal & vertical units automatically if z_factor == 1.0 and geographic CRS
    effective_z = z_factor
    if info.get("is_geographic") and abs(z_factor - 1.0) < 1e-6:
        effective_z = float(info.get("recommended_z_factor", 1.0))
    elif info.get("elevation_units") == "feet" and info.get("is_projected") and abs(z_factor - 1.0) < 1e-6:
        effective_z = 0.3048
    if scale > 0 and scale != 1.0:
        effective_z = effective_z / scale

    os.makedirs(os.path.dirname(os.path.abspath(out_tif)), exist_ok=True)

    if engine == "richdem":
        if not HAS_RICHDEM:
            return {
                "success": False,
                "error": "RichDEM engine was requested but RichDEM is not installed in this Python environment. Use engine='gdal' or engine='whitebox'.",
            }
        # RichDEM path when installed
        with rasterio.open(src_path) as src:
            arr = src.read(1).astype(np.float64)
            mask = ~np.isfinite(arr)
            if src.nodata is not None:
                mask |= np.isclose(arr, float(src.nodata))
            rda = rd.rdarray(np.where(mask, np.nan, arr), no_data=np.nan)
            rda.geotransform = src.transform.to_gdal()
            slope = rd.TerrainAttribute(rda, attribute="slope_radians")
            aspect = rd.TerrainAttribute(rda, attribute="aspect") * math.pi / 180.0
            zen = math.radians(90.0 - altitude)
            az = math.radians((360.0 - azimuth + 90.0) % 360.0)
            hs = 255.0 * (math.cos(zen) * np.cos(slope) + math.sin(zen) * np.sin(slope) * np.cos(az - aspect))
            hs_u8 = np.where(mask, 0, np.clip(np.rint(hs), 0, 255)).astype(np.uint8)
            profile = src.profile.copy()
            profile.update(driver="GTiff", dtype="uint8", count=1, nodata=0, compress="lzw")
            with rasterio.open(out_tif, "w", **profile) as dst:
                dst.write(hs_u8, 1)
            if out_png:
                _apply_viz_and_save_png(hs, mask, out_png, brightness, contrast, transparent_nodata)
            wgs_bounds = _wgs84_bounds(src)
            return {
                "success": True,
                "engine": "richdem",
                "algorithm": algorithm,
                "width": int(src.width),
                "height": int(src.height),
                "crs": info.get("crs"),
                "bounds": wgs_bounds,
                "effective_z_factor": effective_z,
                "geotiff_path": out_tif,
                "png_path": out_png,
            }

    if engine == "whitebox":
        if not HAS_WHITEBOX:
            return {
                "success": False,
                "error": "WhiteboxTools engine was requested but the 'whitebox' package is not available.",
            }
        wbt = whitebox.WhiteboxTools()
        wbt.set_verbose_mode(False)
        try:
            if multidirectional:
                ok = wbt.multidirectional_hillshade(
                    dem=os.path.abspath(src_path),
                    output=os.path.abspath(out_tif),
                    altitude=altitude,
                    zfactor=effective_z,
                )
            else:
                ok = wbt.hillshade(
                    dem=os.path.abspath(src_path),
                    output=os.path.abspath(out_tif),
                    azimuth=azimuth,
                    altitude=altitude,
                    zfactor=effective_z,
                )
            if not os.path.exists(out_tif):
                return {"success": False, "error": f"WhiteboxTools hillshade failed to produce output GeoTIFF (return={ok})."}
            with rasterio.open(out_tif) as out_src:
                hs_data = out_src.read(1).astype(np.float64)
                mask = ~np.isfinite(hs_data)
                if out_src.nodata is not None:
                    mask |= np.isclose(hs_data, float(out_src.nodata))
                # Normalize 0..1 or 0..32767 if WBT wrote float/int16
                valid = hs_data[~mask]
                if valid.size and float(np.max(valid)) <= 1.05:
                    hs_data = hs_data * 255.0
                if out_png:
                    _apply_viz_and_save_png(hs_data, mask, out_png, brightness, contrast, transparent_nodata)
                return {
                    "success": True,
                    "engine": "whitebox",
                    "algorithm": "multidirectional" if multidirectional else "horn",
                    "width": int(out_src.width),
                    "height": int(out_src.height),
                    "crs": out_src.crs.to_string() if out_src.crs else info.get("crs"),
                    "bounds": _wgs84_bounds(out_src),
                    "effective_z_factor": effective_z,
                    "geotiff_path": out_tif,
                    "png_path": out_png,
                }
        except Exception as exc:
            return {"success": False, "error": f"WhiteboxTools hillshade error: {exc}"}

    if engine != "gdal":
        return {"success": False, "error": f"Unsupported hillshade engine '{engine}'. Choose 'gdal', 'whitebox', or 'richdem'."}

    # Default GDAL-backed engine (rasterio + numpy)
    with rasterio.open(src_path) as src:
        profile = src.profile.copy()
        out_w, out_h = src.width, src.height
        transform = src.transform
        res_x, res_y = abs(float(src.res[0])), abs(float(src.res[1]))

        if output_res > 0 and not info.get("is_geographic"):
            scale_x = res_x / output_res
            scale_y = res_y / output_res
            out_w = max(4, int(round(src.width * scale_x)))
            out_h = max(4, int(round(src.height * scale_y)))
            transform = src.transform * src.transform.scale(src.width / out_w, src.height / out_h)
            res_x, res_y = output_res, output_res

        arr = src.read(
            1,
            out_shape=(out_h, out_w),
            resampling=Resampling.bilinear,
        ).astype(np.float64)

        mask = ~np.isfinite(arr)
        if src.nodata is not None and not (isinstance(src.nodata, float) and math.isnan(src.nodata)):
            mask |= np.isclose(arr, float(src.nodata))

        # Fill NoData with nearest valid median locally to prevent edge bleed around NoData boundaries
        valid = arr[~mask]
        fill_val = float(np.median(valid)) if valid.size else 0.0
        elev = np.where(mask, fill_val, arr)

        algo_used = "zevenbergen_thorne" if algorithm == "zevenbergen_thorne" else ("multidirectional" if multidirectional else "horn")
        dzdx, dzdy = _compute_gradients(elev, res_x, res_y, algorithm=algo_used, compute_edges=compute_edges)

        if multidirectional:
            # USGS / GDAL -multidirectional weighted azimuth illumination (225, 270, 315, 360)
            weights = [(225.0, 0.15), (270.0, 0.30), (315.0, 0.35), (360.0, 0.20)]
            hs = np.zeros_like(elev, dtype=np.float64)
            for az_i, w_i in weights:
                hs += w_i * _hillshade_from_gradients(dzdx, dzdy, az_i, altitude, effective_z)
        else:
            hs = _hillshade_from_gradients(dzdx, dzdy, azimuth, altitude, effective_z)

        # Mask out borders if compute_edges is false
        if not compute_edges and out_h > 2 and out_w > 2:
            mask[0, :] = True
            mask[-1, :] = True
            mask[:, 0] = True
            mask[:, -1] = True

        hs_u8 = np.where(mask, 0, np.clip(np.rint(hs), 0, 255)).astype(np.uint8)
        profile.update(
            driver="GTiff",
            dtype="uint8",
            count=1,
            width=out_w,
            height=out_h,
            transform=transform,
            nodata=0,
            compress="lzw",
        )
        with rasterio.open(out_tif, "w", **profile) as dst:
            dst.write(hs_u8, 1)
            dst.update_tags(
                TOOL="Veracity Maps Terrain Analysis",
                ENGINE="GDAL",
                ALGORITHM=algo_used,
                AZIMUTH=str(azimuth),
                ALTITUDE=str(altitude),
                Z_FACTOR=str(effective_z),
                MULTIDIRECTIONAL=str(multidirectional),
            )

        if out_png:
            _apply_viz_and_save_png(hs, mask, out_png, brightness, contrast, transparent_nodata)

        wgs_bounds = _wgs84_bounds(src)
        return {
            "success": True,
            "engine": "gdal",
            "algorithm": algo_used,
            "width": int(out_w),
            "height": int(out_h),
            "crs": info.get("crs"),
            "bounds": wgs_bounds,
            "effective_z_factor": effective_z,
            "geotiff_path": out_tif,
            "png_path": out_png,
        }


def _chaikin_smooth(coords, iterations=1):
    pts = list(coords)
    for _ in range(iterations):
        if len(pts) < 3:
            break
        closed = pts[0] == pts[-1]
        new_pts = [] if closed else [pts[0]]
        for i in range(len(pts) - 1):
            p0 = pts[i]
            p1 = pts[i + 1]
            q = (0.75 * p0[0] + 0.25 * p1[0], 0.75 * p0[1] + 0.25 * p1[1])
            r = (0.25 * p0[0] + 0.75 * p1[0], 0.25 * p0[1] + 0.75 * p1[1])
            new_pts.extend([q, r])
        if closed:
            new_pts.append(new_pts[0])
        else:
            new_pts.append(pts[-1])
        pts = new_pts
    return pts


def cmd_contours(payload):
    src_path = payload.get("raster_path", "")
    out_gpkg = payload.get("output_gpkg_path", "")
    out_geojson = payload.get("output_geojson_path", "")
    engine = str(payload.get("engine", "gdal")).lower().strip()
    interval = float(payload.get("interval", 5.0))
    base_contour = float(payload.get("base_contour", 0.0) or 0.0)
    min_elev_param = payload.get("min_elevation")
    max_elev_param = payload.get("max_elevation")
    index_interval = float(payload.get("index_interval", 0.0) or 0.0)
    smooth = bool(payload.get("smooth", False))
    elev_field = str(payload.get("elevation_field", "elevation") or "elevation").strip()

    if interval <= 0:
        return {"success": False, "error": "Contour interval must be greater than 0."}

    info = inspect_dem(src_path)
    if not info.get("valid_dem"):
        return {"success": False, "error": info.get("error", "Invalid DEM raster"), "inspection": info}

    stats = info.get("statistics", {})
    dem_min = float(stats.get("min", 0.0))
    dem_max = float(stats.get("max", 0.0))
    min_e = float(min_elev_param) if min_elev_param is not None else dem_min
    max_e = float(max_elev_param) if max_elev_param is not None else dem_max

    if index_interval <= 0:
        index_interval = interval * 5.0

    os.makedirs(os.path.dirname(os.path.abspath(out_gpkg or out_geojson)), exist_ok=True)

    geoms = []
    elev_vals = []
    is_index_vals = []
    src_crs_str = info.get("crs") or "EPSG:4326"

    if engine == "whitebox":
        if not HAS_WHITEBOX:
            return {"success": False, "error": "WhiteboxTools engine requested but 'whitebox' is not installed."}
        wbt = whitebox.WhiteboxTools()
        wbt.set_verbose_mode(False)
        with tempfile.TemporaryDirectory() as tmpdir:
            shp_out = os.path.join(tmpdir, "wbt_contours.shp")
            try:
                wbt.contours_from_raster(
                    i=os.path.abspath(src_path),
                    output=shp_out,
                    interval=interval,
                    base=base_contour,
                    smooth=3 if smooth else 0,
                )
                if not os.path.exists(shp_out):
                    return {"success": False, "error": "WhiteboxTools contours_from_raster failed to generate output."}
                gdf_wbt = gpd.read_file(shp_out)
                if not gdf_wbt.crs and src_crs_str:
                    gdf_wbt = gdf_wbt.set_crs(src_crs_str)
                elev_col = "ELEV" if "ELEV" in gdf_wbt.columns else next((c for c in gdf_wbt.columns if c != "geometry"), None)
                for _, row in gdf_wbt.iterrows():
                    if row.geometry is None or row.geometry.is_empty:
                        continue
                    val = float(row[elev_col]) if elev_col else 0.0
                    if val < min_e - 1e-9 or val > max_e + 1e-9:
                        continue
                    geoms.append(row.geometry)
                    elev_vals.append(val)
                    rem = abs((val - base_contour) / index_interval - round((val - base_contour) / index_interval))
                    is_index_vals.append(rem < 1e-4)
            except Exception as exc:
                return {"success": False, "error": f"WhiteboxTools contour error: {exc}"}
    elif engine == "gdal":
        with rasterio.open(src_path) as src:
            # Guard huge rasters with gentle decimation only above 2048px for interactive contour safety
            h, w = src.height, src.width
            scale = max(h / 2048.0, w / 2048.0, 1.0)
            out_h = max(2, int(round(h / scale)))
            out_w = max(2, int(round(w / scale)))
            arr = src.read(1, out_shape=(out_h, out_w), resampling=Resampling.bilinear).astype(np.float64)
            transform = src.transform * src.transform.scale(w / out_w, h / out_h)

            mask = ~np.isfinite(arr)
            if src.nodata is not None and not (isinstance(src.nodata, float) and math.isnan(src.nodata)):
                mask |= np.isclose(arr, float(src.nodata))

            masked_arr = np.ma.masked_array(arr, mask=mask)
            cols = np.arange(out_w) + 0.5
            rows = np.arange(out_h) + 0.5
            xs = transform.c + cols * transform.a
            ys = transform.f + rows * transform.e
            if len(xs) > 1 and xs[0] > xs[-1]:
                xs = np.ascontiguousarray(xs[::-1])
                masked_arr = masked_arr[:, ::-1]
            if len(ys) > 1 and ys[0] > ys[-1]:
                ys = np.ascontiguousarray(ys[::-1])
                masked_arr = masked_arr[::-1, :]
            masked_arr = np.ma.masked_array(np.ascontiguousarray(masked_arr.data), mask=np.ascontiguousarray(masked_arr.mask))

            start_k = math.ceil((min_e - base_contour) / interval)
            end_k = math.floor((max_e - base_contour) / interval)
            levels = [round(base_contour + k * interval, 6) for k in range(start_k, end_k + 1)]
            # Cap extreme level count to avoid memory exhaustion on bad parameters
            if len(levels) > 500:
                return {
                    "success": False,
                    "error": f"Contour interval ({interval}) across elevation range [{min_e:.1f}, {max_e:.1f}] produces {len(levels)} levels (limit 500). Increase the contour interval.",
                }

            cg = contourpy.contour_generator(x=xs, y=ys, z=masked_arr, name="serial")
            for lvl in levels:
                lines = cg.lines(lvl)
                rem = abs((lvl - base_contour) / index_interval - round((lvl - base_contour) / index_interval))
                is_idx = rem < 1e-4
                for seg in lines:
                    if len(seg) < 2:
                        continue
                    coords = [(float(pt[0]), float(pt[1])) for pt in seg]
                    if smooth and len(coords) >= 3:
                        coords = _chaikin_smooth(coords, iterations=1)
                    geoms.append(LineString(coords))
                    elev_vals.append(lvl)
                    is_index_vals.append(is_idx)
    else:
        return {"success": False, "error": f"Unsupported contours engine '{engine}'. Choose 'gdal' or 'whitebox'."}

    if len(geoms) == 0:
        gdf = gpd.GeoDataFrame(
            {elev_field: [], "is_index": [], "interval": [], "units": []},
            geometry=[],
            crs=src_crs_str,
        )
    else:
        gdf = gpd.GeoDataFrame(
            {
                elev_field: elev_vals,
                "is_index": is_index_vals,
                "interval": [interval] * len(geoms),
                "units": [info.get("elevation_units", "meters")] * len(geoms),
            },
            geometry=geoms,
            crs=src_crs_str,
        )

    if out_gpkg:
        gdf.to_file(out_gpkg, layer="contours", driver="GPKG")

    gdf_wgs = gdf.to_crs("EPSG:4326") if (len(gdf) > 0 and gdf.crs) else gdf
    if out_geojson:
        gdf_wgs.to_file(out_geojson, driver="GeoJSON")

    is_estimated = bool(payload.get("is_estimated", False))
    features = []
    for idx, row in gdf_wgs.iterrows():
        props = {
            elev_field: float(row[elev_field]),
            "is_index": bool(row["is_index"]),
            "interval": float(row["interval"]),
            "units": str(row["units"]),
            "contour_type": "index" if bool(row["is_index"]) else "intermediate",
        }
        if is_estimated:
            props["is_estimated"] = True
            props["elevation_type"] = "APPROXIMATE / RELATIVE ELEVATION"
        features.append({
            "geometry": mapping(row.geometry),
            "properties": props,
        })

    return {
        "success": True,
        "engine": engine,
        "crs": src_crs_str,
        "elevation_units": info.get("elevation_units", "meters"),
        "is_estimated": is_estimated,
        "interval": interval,
        "index_interval": index_interval,
        "base_contour": base_contour,
        "elevation_field": elev_field,
        "feature_count": len(features),
        "index_count": sum(1 for v in is_index_vals if v),
        "gpkg_path": out_gpkg,
        "geojson_path": out_geojson,
        "features": features,
    }


def cmd_derivative(payload):
    """Computes Slope or Aspect GeoTIFF via GDAL, WhiteboxTools, or optional RichDEM."""
    src_path = payload.get("raster_path", "")
    out_tif = payload.get("output_geotiff_path", "")
    op = str(payload.get("operation", "slope")).lower().strip()
    engine = str(payload.get("engine", "whitebox" if HAS_WHITEBOX else "gdal")).lower().strip()

    info = inspect_dem(src_path)
    if not info.get("valid_dem"):
        return {"success": False, "error": info.get("error", "Invalid DEM raster")}

    os.makedirs(os.path.dirname(os.path.abspath(out_tif)), exist_ok=True)

    if engine == "whitebox":
        if not HAS_WHITEBOX:
            return {"success": False, "error": "WhiteboxTools engine not available."}
        wbt = whitebox.WhiteboxTools()
        wbt.set_verbose_mode(False)
        z_f = float(info.get("recommended_z_factor", 1.0)) if info.get("is_geographic") else 1.0
        if op == "aspect":
            wbt.aspect(dem=os.path.abspath(src_path), output=os.path.abspath(out_tif), zfactor=z_f)
        else:
            wbt.slope(dem=os.path.abspath(src_path), output=os.path.abspath(out_tif), zfactor=z_f, units="degrees")
        if not os.path.exists(out_tif):
            return {"success": False, "error": f"WhiteboxTools {op} failed."}
        return {"success": True, "engine": "whitebox", "operation": op, "geotiff_path": out_tif}

    if engine == "richdem":
        if not HAS_RICHDEM:
            return {"success": False, "error": "RichDEM is not installed in this environment."}
        with rasterio.open(src_path) as src:
            arr = src.read(1).astype(np.float64)
            rda = rd.rdarray(arr, no_data=src.nodata if src.nodata is not None else np.nan)
            attr = "aspect" if op == "aspect" else "slope_degrees"
            res = rd.TerrainAttribute(rda, attribute=attr)
            prof = src.profile.copy()
            prof.update(driver="GTiff", dtype="float32", count=1, compress="lzw")
            with rasterio.open(out_tif, "w", **prof) as dst:
                dst.write(np.asarray(res, dtype=np.float32), 1)
        return {"success": True, "engine": "richdem", "operation": op, "geotiff_path": out_tif}

    # GDAL fallback
    with rasterio.open(src_path) as src:
        arr = src.read(1).astype(np.float64)
        mask = ~np.isfinite(arr)
        if src.nodata is not None:
            mask |= np.isclose(arr, float(src.nodata))
        valid = arr[~mask]
        filled = np.where(mask, float(np.median(valid)) if valid.size else 0.0, arr)
        z_f = float(info.get("recommended_z_factor", 1.0)) if info.get("is_geographic") else 1.0
        dzdx, dzdy = _compute_gradients(filled, abs(src.res[0]), abs(src.res[1]))
        if op == "aspect":
            out_arr = np.degrees(np.arctan2(dzdy, -dzdx))
            out_arr = np.where(out_arr < 0, out_arr + 360.0, out_arr)
        else:
            out_arr = np.degrees(np.arctan(np.hypot(dzdx * z_f, dzdy * z_f)))
        out_arr = np.where(mask, -9999.0, out_arr).astype(np.float32)
        prof = src.profile.copy()
        prof.update(driver="GTiff", dtype="float32", count=1, nodata=-9999.0, compress="lzw")
        with rasterio.open(out_tif, "w", **prof) as dst:
            dst.write(out_arr, 1)
    return {"success": True, "engine": "gdal", "operation": op, "geotiff_path": out_tif}


def main():
    if len(sys.argv) < 2:
        print(json.dumps({"success": False, "error": "Missing command"}))
        sys.exit(1)
    cmd = sys.argv[1].lower().strip()
    payload = {}
    if len(sys.argv) >= 3:
        arg = sys.argv[2]
        if os.path.isfile(arg):
            with open(arg, "r", encoding="utf-8") as f:
                payload = json.load(f)
        else:
            payload = json.loads(arg)

def _polygonize_classified_zones(zone_arr, val_arr, valid_mask, transform, src_crs, class_meta, simplify_tol, max_features=800):
    """Polygonizes discrete terrain zones into simplified WGS84 GeoJSON features (never 1 polygon per pixel)."""
    features = []
    if src_crs is None:
        src_crs = "EPSG:4326"
    mask = valid_mask & (zone_arr > 0)
    if not np.any(mask):
        return features

    grouped = {}
    for geom_dict, zone_val in rio_shapes(zone_arr.astype(np.int32), mask=mask, transform=transform):
        zid = int(zone_val)
        if zid <= 0 or zid not in class_meta:
            continue
        geom = shapely_shape(geom_dict)
        if geom.is_empty:
            continue
        if simplify_tol > 0:
            geom = geom.simplify(simplify_tol, preserve_topology=True)
        if geom.is_empty or geom.area <= 0:
            continue
        grouped.setdefault(zid, []).append(geom)

    # Sort each zone's polygons by area descending and cap total features cleanly
    per_class_cap = max(20, max_features // max(1, len(class_meta)))
    for zid, geoms in sorted(grouped.items()):
        geoms.sort(key=lambda g: g.area, reverse=True)
        geoms = geoms[:per_class_cap]
        meta = class_meta[zid]
        z_vals = val_arr[valid_mask & (zone_arr == zid)]
        mean_val = float(np.mean(z_vals)) if z_vals.size else 0.0
        min_val = float(np.min(z_vals)) if z_vals.size else 0.0
        max_val = float(np.max(z_vals)) if z_vals.size else 0.0
        for g in geoms:
            g_dict = mapping(g)
            if str(src_crs).upper() != "EPSG:4326":
                try:
                    g_dict = transform_geom(src_crs, "EPSG:4326", g_dict)
                except Exception:
                    pass
            props = dict(meta)
            props["_zone_min"] = round(min_val, 3)
            props["_zone_max"] = round(max_val, 3)
            props["_zone_mean"] = round(mean_val, 3)
            features.append({
                "type": "Feature",
                "geometry": g_dict,
                "properties": props,
            })
    return features


def _compute_slope_or_aspect_array(src_path, op, engine, info, units="degrees", out_tif=""):
    """Computes continuous slope or aspect array + writes GeoTIFF."""
    if engine == "whitebox" and HAS_WHITEBOX and out_tif:
        wbt = whitebox.WhiteboxTools()
        wbt.set_verbose_mode(False)
        z_f = float(info.get("recommended_z_factor", 1.0)) if info.get("is_geographic") else 1.0
        if op == "aspect":
            wbt.aspect(dem=os.path.abspath(src_path), output=os.path.abspath(out_tif), zfactor=z_f)
        else:
            wbt_units = "percent" if units in ("percent", "percentage") else "degrees"
            wbt.slope(dem=os.path.abspath(src_path), output=os.path.abspath(out_tif), zfactor=z_f, units=wbt_units)
        if os.path.exists(out_tif):
            with rasterio.open(out_tif) as dst:
                arr = dst.read(1).astype(np.float64)
                mask = ~np.isfinite(arr)
                if dst.nodata is not None:
                    mask |= np.isclose(arr, float(dst.nodata))
                return arr, ~mask, dst.transform, dst.crs, abs(dst.res[0]), abs(dst.res[1]), "whitebox"

    with rasterio.open(src_path) as src:
        arr = src.read(1).astype(np.float64)
        mask = ~np.isfinite(arr)
        if src.nodata is not None:
            mask |= np.isclose(arr, float(src.nodata))
        valid = arr[~mask]
        filled = np.where(mask, float(np.median(valid)) if valid.size else 0.0, arr)
        z_f = float(info.get("recommended_z_factor", 1.0)) if info.get("is_geographic") else 1.0
        dzdx, dzdy = _compute_gradients(filled, abs(src.res[0]), abs(src.res[1]))
        slope_rad = np.arctan(np.hypot(dzdx * z_f, dzdy * z_f))
        if op == "aspect":
            # 0=North, 90=East, 180=South, 270=West; flat where gradient ~0
            grad_mag = np.hypot(dzdx * z_f, dzdy * z_f)
            aspect_deg = np.degrees(np.arctan2(dzdx, -dzdy))
            aspect_deg = np.where(aspect_deg < 0, aspect_deg + 360.0, aspect_deg)
            out_arr = np.where(grad_mag < 1e-6, -1.0, aspect_deg)
        else:
            if units in ("percent", "percentage"):
                out_arr = np.tan(slope_rad) * 100.0
            else:
                out_arr = np.degrees(slope_rad)
        if out_tif:
            out_write = np.where(mask, -9999.0, out_arr).astype(np.float32)
            prof = src.profile.copy()
            prof.update(driver="GTiff", dtype="float32", count=1, nodata=-9999.0, compress="lzw")
            with rasterio.open(out_tif, "w", **prof) as dst:
                dst.write(out_write, 1)
        return out_arr, ~mask, src.transform, src.crs, abs(src.res[0]), abs(src.res[1]), "gdal"


def cmd_slope(payload):
    """Generates simplified polygonized Slope GeoJSON + GeoTIFF from a validated DEM."""
    src_path = payload.get("raster_path", "")
    out_tif = payload.get("output_geotiff_path", "")
    out_geojson = payload.get("output_geojson_path", "")
    units = str(payload.get("units", "degrees")).lower().strip()
    if units not in ("degrees", "percent", "percentage"):
        units = "degrees"
    engine = str(payload.get("engine", "gdal")).lower().strip()
    simplify_tol = float(payload.get("simplify_tolerance") or 0.0)
    is_estimated = bool(payload.get("is_estimated", False))

    info = inspect_dem(src_path)
    if not info.get("valid_dem"):
        return {"success": False, "error": info.get("error", "Invalid DEM raster")}

    if out_tif:
        os.makedirs(os.path.dirname(os.path.abspath(out_tif)), exist_ok=True)
    if out_geojson:
        os.makedirs(os.path.dirname(os.path.abspath(out_geojson)), exist_ok=True)

    slope_arr, valid_mask, tf, src_crs, rx, ry, used_engine = _compute_slope_or_aspect_array(
        src_path, "slope", engine, info, units=units, out_tif=out_tif
    )
    if simplify_tol <= 0:
        simplify_tol = max(rx, ry) * 1.5

    # Default classification breaks (degrees or percentage)
    raw_ranges = payload.get("classification_ranges")
    if isinstance(raw_ranges, list) and len(raw_ranges) >= 2:
        breaks = sorted(float(x) for x in raw_ranges)
    elif units in ("percent", "percentage"):
        breaks = [0.0, 5.0, 15.0, 30.0, 60.0, 9999.0]
    else:
        breaks = [0.0, 5.0, 15.0, 30.0, 45.0, 90.0]

    labels = ["Flat", "Gentle", "Moderate", "Steep", "Very Steep", "Extreme"]
    ramp = payload.get("color_ramp") or ["#22c55e", "#84cc16", "#eab308", "#f97316", "#ef4444", "#991b1b"]

    zone_arr = np.zeros(slope_arr.shape, dtype=np.int32)
    class_meta = {}
    for idx in range(len(breaks) - 1):
        zid = idx + 1
        lo, hi = breaks[idx], breaks[idx + 1]
        in_bin = valid_mask & (slope_arr >= lo) & (slope_arr < hi if idx < len(breaks) - 2 else slope_arr <= hi)
        zone_arr[in_bin] = zid
        lbl = labels[idx] if idx < len(labels) else f"Class {zid}"
        clr = ramp[idx % len(ramp)]
        class_meta[zid] = {
            "min_slope": round(lo, 2),
            "max_slope": round(hi, 2),
            "slope_class": lbl,
            "color": clr,
            "units": units,
        }

    raw_features = _polygonize_classified_zones(zone_arr, slope_arr, valid_mask, tf, src_crs, class_meta, simplify_tol)
    features = []
    for f in raw_features:
        p = f["properties"]
        features.append({
            "type": "Feature",
            "geometry": f["geometry"],
            "properties": {
                "min_slope": p["min_slope"],
                "max_slope": p["max_slope"],
                "mean_slope": p["_zone_mean"],
                "slope_class": p["slope_class"],
                "color": p["color"],
                "units": p["units"],
                "is_estimated": is_estimated,
            },
        })

    fc = {"type": "FeatureCollection", "features": features}
    if out_geojson:
        with open(out_geojson, "w", encoding="utf-8") as fp:
            json.dump(fc, fp)

    return {
        "success": True,
        "engine": used_engine,
        "crs": "EPSG:4326",
        "units": units,
        "feature_count": len(features),
        "geotiff_path": out_tif,
        "geojson_path": out_geojson,
        "features": features,
    }


def cmd_aspect(payload):
    """Generates simplified polygonized Aspect GeoJSON + GeoTIFF from a validated DEM."""
    src_path = payload.get("raster_path", "")
    out_tif = payload.get("output_geotiff_path", "")
    out_geojson = payload.get("output_geojson_path", "")
    engine = str(payload.get("engine", "gdal")).lower().strip()
    simplify_tol = float(payload.get("simplify_tolerance") or 0.0)
    is_estimated = bool(payload.get("is_estimated", False))

    info = inspect_dem(src_path)
    if not info.get("valid_dem"):
        return {"success": False, "error": info.get("error", "Invalid DEM raster")}

    if out_tif:
        os.makedirs(os.path.dirname(os.path.abspath(out_tif)), exist_ok=True)
    if out_geojson:
        os.makedirs(os.path.dirname(os.path.abspath(out_geojson)), exist_ok=True)

    aspect_arr, valid_mask, tf, src_crs, rx, ry, used_engine = _compute_slope_or_aspect_array(
        src_path, "aspect", engine, info, out_tif=out_tif
    )
    if simplify_tol <= 0:
        simplify_tol = max(rx, ry) * 1.5

    # 1=Flat terrain, 2..9 = N, NE, E, SE, S, SW, W, NW
    dirs = [
        (1, "Flat terrain", "Flat", -1.0, "#9ca3af"),
        (2, "North", "N", 0.0, "#ef4444"),
        (3, "Northeast", "NE", 45.0, "#f97316"),
        (4, "East", "E", 90.0, "#eab308"),
        (5, "Southeast", "SE", 135.0, "#84cc16"),
        (6, "South", "S", 180.0, "#22c55e"),
        (7, "Southwest", "SW", 225.0, "#06b6d4"),
        (8, "West", "W", 270.0, "#3b82f6"),
        (9, "Northwest", "NW", 315.0, "#8b5cf6"),
    ]
    zone_arr = np.zeros(aspect_arr.shape, dtype=np.int32)
    flat_mask = valid_mask & (aspect_arr < 0)
    zone_arr[flat_mask] = 1
    sloped_mask = valid_mask & (aspect_arr >= 0)
    zone_arr[sloped_mask & ((aspect_arr >= 337.5) | (aspect_arr < 22.5))] = 2
    zone_arr[sloped_mask & (aspect_arr >= 22.5) & (aspect_arr < 67.5)] = 3
    zone_arr[sloped_mask & (aspect_arr >= 67.5) & (aspect_arr < 112.5)] = 4
    zone_arr[sloped_mask & (aspect_arr >= 112.5) & (aspect_arr < 157.5)] = 5
    zone_arr[sloped_mask & (aspect_arr >= 157.5) & (aspect_arr < 202.5)] = 6
    zone_arr[sloped_mask & (aspect_arr >= 202.5) & (aspect_arr < 247.5)] = 7
    zone_arr[sloped_mask & (aspect_arr >= 247.5) & (aspect_arr < 292.5)] = 8
    zone_arr[sloped_mask & (aspect_arr >= 292.5) & (aspect_arr < 337.5)] = 9

    class_meta = {
        zid: {
            "aspect_direction": full_name,
            "aspect_class": short_cls,
            "aspect_degrees": deg,
            "color": clr,
        }
        for zid, full_name, short_cls, deg, clr in dirs
    }
    raw_features = _polygonize_classified_zones(zone_arr, aspect_arr, valid_mask, tf, src_crs, class_meta, simplify_tol)
    features = []
    for f in raw_features:
        p = f["properties"]
        deg_val = p["aspect_degrees"] if p["aspect_direction"] == "Flat terrain" else p["_zone_mean"]
        features.append({
            "type": "Feature",
            "geometry": f["geometry"],
            "properties": {
                "aspect_degrees": round(float(deg_val), 2),
                "aspect_direction": p["aspect_direction"],
                "aspect_class": p["aspect_class"],
                "color": p["color"],
                "is_estimated": is_estimated,
            },
        })

    fc = {"type": "FeatureCollection", "features": features}
    if out_geojson:
        with open(out_geojson, "w", encoding="utf-8") as fp:
            json.dump(fc, fp)

    return {
        "success": True,
        "engine": used_engine,
        "crs": "EPSG:4326",
        "feature_count": len(features),
        "geotiff_path": out_tif,
        "geojson_path": out_geojson,
        "features": features,
    }


def main():
    if len(sys.argv) < 2:
        print(json.dumps({"success": False, "error": "Missing command"}))
        sys.exit(1)
    cmd = sys.argv[1].lower().strip()
    payload = {}
    if len(sys.argv) >= 3:
        arg = sys.argv[2]
        if os.path.isfile(arg):
            with open(arg, "r", encoding="utf-8") as f:
                payload = json.load(f)
        else:
            payload = json.loads(arg)

    dispatch = {
        "engines": cmd_engines,
        "inspect": cmd_inspect,
        "inspect_layer": cmd_inspect_layer,
        "reconstruct": cmd_reconstruct,
        "recommend": cmd_recommend,
        "hillshade": cmd_hillshade,
        "contours": cmd_contours,
        "slope": cmd_slope,
        "aspect": cmd_aspect,
        "derivative": cmd_derivative,
    }
    fn = dispatch.get(cmd)
    if not fn:
        print(json.dumps({"success": False, "error": f"Unknown terrain command: {cmd}"}))
        sys.exit(1)
    res = fn(payload)
    print(json.dumps(res))


if __name__ == "__main__":
    main()
