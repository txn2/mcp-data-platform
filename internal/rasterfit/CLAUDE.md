# internal/rasterfit/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/rasterfit/`**: A raster image (PNG, JPEG, GIF, WebP, BMP) reduced to fit a box, decoded in the platform under a bound on the memory its pixels take and one image at a time per process (#2697): the tile worker hands the renderer the reduced copy, and an image whose header declares more pixels than the bound is refused before it is decoded
