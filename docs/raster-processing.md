# Raster Processing

Veracity Maps provides lightweight raster processing in temporary workspace storage while preserving original source files:

- **Spatial Operations (`POST /api/raster/*`):** Clip, reproject, resample, band-math calculator, align, and mosaic.
- **Visual Enhancement:** Background transparency removal (Euclidean color distance + edge defringing), contrast/CLAHE, sharpening, denoising, brightness/grayscale, and optional Real-ESRGAN upscaling.
- **Statistics & Previews:** Band histograms, min/max/mean/std, NoData inspection, and on-demand PNG previews.
