"""
AI-Assisted Terrain Quality Assessment.
Evaluates missing elevation values, discontinuities/spikes, unexpected ranges,
CRS issues, and vertical-unit mismatches without altering source DEMs.
"""

import numpy as np
import rasterio
from dem_analysis import inspect_dem, _sample_raster_array


def assess_terrain_quality(path, inspection=None):
    info = inspection if inspection is not None else inspect_dem(path)
    if not info.get("valid_dem"):
        return {
            "status": "invalid",
            "confidence": info.get("confidence", 0.9),
            "warnings": [info.get("error", "Invalid DEM raster")],
            "checks": {"valid_dem": False},
        }

    warnings = []
    stats = info.get("statistics", {})
    nodata_ratio = float(info.get("nodata_ratio", 0.0))
    min_e = float(stats.get("min", 0.0))
    max_e = float(stats.get("max", 0.0))
    relief = float(stats.get("relief", 0.0))

    # 1. Missing elevation / NoData check
    if nodata_ratio > 0.35:
        warnings.append(f"High NoData coverage ({nodata_ratio * 100:.1f}%): contours and hillshade will contain large masked voids.")
    elif nodata_ratio > 0.05:
        warnings.append(f"Moderate NoData regions detected ({nodata_ratio * 100:.1f}%): NoData masking will be applied.")

    # 2. CRS check
    if not info.get("has_crs"):
        warnings.append("Missing CRS definition: spatial alignment and metric slope/hillshade calculations may be inaccurate.")
    elif info.get("is_geographic"):
        warnings.append(
            f"Geographic CRS ({info.get('crs')}) uses degree horizontal units; automatic Z-factor ({info.get('recommended_z_factor')}) is recommended for accurate slope/hillshade."
        )

    # 3. Unexpected elevation ranges (Earth range ~ -430m to 8850m)
    if min_e < -500 or max_e > 9000:
        warnings.append(f"Unexpected elevation range [{min_e:.1f}, {max_e:.1f}] {info.get('elevation_units')}: check for unmasked sentinel NoData values (e.g., -9999 or -32768) or unit mismatch.")
    if relief < 0.01:
        warnings.append("Near-zero elevation relief: raster appears completely flat; contour generation may return zero lines.")

    # 4. Vertical unit mismatch heuristic
    if info.get("elevation_units") == "feet" and info.get("is_projected") and "metre" in str(info.get("crs", "")).lower():
        warnings.append("Potential vertical-unit mismatch: elevation is in feet while CRS horizontal units are meters.")

    # 5. Discontinuities / spike detection via Laplacian high-pass on sampled grid
    discontinuity_ratio = 0.0
    try:
        with rasterio.open(path) as src:
            data, mask, _, _ = _sample_raster_array(src, 1, max_dim=512)
            valid = data[~mask]
            if valid.size > 16:
                med = float(np.median(valid))
                mad = float(np.median(np.abs(valid - med))) or 1.0
                filled = np.where(mask, med, data)
                lap = (
                    np.roll(filled, 1, axis=0)
                    + np.roll(filled, -1, axis=0)
                    + np.roll(filled, 1, axis=1)
                    + np.roll(filled, -1, axis=1)
                    - 4.0 * filled
                )
                # Exclude outer 1-pixel border
                inner_lap = np.abs(lap[1:-1, 1:-1])[~mask[1:-1, 1:-1]]
                if inner_lap.size > 0:
                    spike_thresh = max(mad * 6.0, relief * 0.25, 25.0)
                    discontinuity_ratio = float(np.mean(inner_lap > spike_thresh))
                    if discontinuity_ratio > 0.02:
                        warnings.append(
                            f"Suspicious elevation discontinuities detected in {discontinuity_ratio * 100:.1f}% of cells (possible sensor spikes or DSM building edges)."
                        )
    except Exception:
        pass

    confidence = max(0.45, round(float(info.get("confidence", 0.88)) - 0.06 * len(warnings), 2))
    return {
        "status": "warning" if warnings else "good",
        "confidence": confidence,
        "warnings": warnings,
        "checks": {
            "valid_dem": True,
            "nodata_ratio": nodata_ratio,
            "has_crs": info.get("has_crs", False),
            "discontinuity_ratio": round(discontinuity_ratio, 4),
        },
    }
