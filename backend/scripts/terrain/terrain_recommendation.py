"""
AI-Assisted Parameter Recommendations for Hillshade and Contour Generation.
Derives recommendations from DEM resolution, elevation relief, terrain class,
and CRS units without modifying source elevation data.
"""

from dem_analysis import inspect_dem


def _nice_interval(raw_step):
    """Rounds an ideal step to a cartographically clean contour interval."""
    nice_steps = [0.5, 1.0, 2.0, 2.5, 5.0, 10.0, 20.0, 25.0, 50.0, 100.0, 200.0, 250.0, 500.0]
    for s in nice_steps:
        if s >= raw_step:
            return s
    return 500.0


def recommend_terrain_parameters(path, inspection=None):
    info = inspection if inspection is not None else inspect_dem(path)
    if not info.get("valid_dem"):
        return {
            "valid_dem": False,
            "error": info.get("error", "Invalid DEM raster"),
        }

    stats = info.get("statistics", {})
    relief = max(float(stats.get("relief", 10.0)), 0.1)
    terrain = info.get("terrain_classification", "Hilly")
    res_m = info.get("resolution_meters", [10.0, 10.0])
    avg_res_m = max(0.5 * (float(res_m[0]) + float(res_m[1])), 0.1)
    z_factor = float(info.get("recommended_z_factor", 1.0))

    # Target ~15-35 contour bands across elevation relief, clamped by resolution & terrain
    ideal_interval = relief / 22.0
    if terrain == "Flat":
        ideal_interval = min(ideal_interval, 2.0)
    elif terrain == "Lowland":
        ideal_interval = max(min(ideal_interval, 10.0), 2.0)
    elif terrain == "Hilly":
        ideal_interval = max(min(ideal_interval, 25.0), 5.0)
    else:
        ideal_interval = max(ideal_interval, 10.0)

    contour_interval = _nice_interval(ideal_interval)
    if info.get("elevation_units") == "meters" and terrain in ("Lowland", "Hilly") and relief >= 20 and relief <= 150:
        contour_interval = 5.0
    index_interval = contour_interval * 5.0

    # Hillshade illumination recommendations based on terrain steepness
    if terrain in ("Flat", "Lowland"):
        altitude = 30.0  # lower sun angle highlights subtle micro-relief
        multidirectional = True
    elif terrain == "Hilly":
        altitude = 45.0
        multidirectional = False
    else:
        altitude = 50.0  # higher sun angle avoids overly dark cliff shadows
        multidirectional = True

    azimuth = 315.0  # standard NW cartographic illumination
    proc_resolution = round(avg_res_m, 2)

    rationale = (
        f"Classified as {info.get('classification')} over {terrain} terrain "
        f"(relief {relief:.1f} {info.get('elevation_units')}, ~{avg_res_m:.1f} m cell size). "
        f"Recommended {contour_interval:g} {info.get('elevation_units')} contour interval "
        f"(index every {index_interval:g}) and {altitude:g}° sun altitude."
    )

    return {
        "valid_dem": True,
        "dem_classification": info.get("classification"),
        "terrain_classification": terrain,
        "confidence": info.get("confidence", 0.85),
        "rationale": rationale,
        "hillshade": {
            "algorithm": "multidirectional" if multidirectional else "horn",
            "azimuth": azimuth,
            "altitude": altitude,
            "z_factor": z_factor,
            "multidirectional": multidirectional,
            "compute_edges": True,
            "processing_resolution_m": proc_resolution,
        },
        "contours": {
            "interval": contour_interval,
            "index_interval": index_interval,
            "base_contour": 0.0,
            "min_elevation": round(float(stats.get("min", 0.0)), 2),
            "max_elevation": round(float(stats.get("max", 0.0)), 2),
            "elevation_field": "elevation",
            "smooth": False,
        },
    }
