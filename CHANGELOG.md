# v0.1.1 — release candidate (not published)

This release restores SVG holes when callers select even-odd winding and
reduces rasterization work for paths covering only part of a large image.

- Implement `ScannerGV.SetWinding(false)` with an active-edge parity scan
  converter: implicit contour closure, overlapping/self-intersecting contours,
  clipping, gradients and subpixel antialiasing. Nonzero fills keep the existing
  vector rasterizer. The parity path uses one row of mask storage and 16
  vertical antialiasing samples.
- Restrict vector rasterization to occupied scanlines and, for closed in-bounds
  paths, occupied columns. Preserve vector arithmetic mode and original
  clipping behavior. Recognize closed boundaries split across stroke pieces.
- Add pixel-equivalence tests against the original full-canvas rasterizer,
  plus even-odd coverage, gradient, clipping and winding-reset regressions.

The module path remains `github.com/srwiley/rasterx`; the fork is published at
`github.com/neomantra/rasterx`. Consumers retaining the original import path
must update their own replacement to the new fork version. A dependency's
`replace` directive does not propagate to its consumers.

## Publication order

1. Publish the reviewed master commit and tag `v0.1.1` to the **nm** remote
   (`neomantra/rasterx`), not the upstream **origin** remote.
2. Verify the module can be downloaded as `github.com/neomantra/rasterx@v0.1.1`.
3. Update and test oksvg against that version before releasing oksvg v0.1.7.

Branch pushes are separate from release publication; no release tag has been created.

## Validation before publication

Standalone tests and vet pass with `GOWORK=off CGO_ENABLED=0`.
Testing oksvg with the local rasterx candidate produces three golden failures:
`gradient_userspace@1x`, `pattern_fill@1x` and `pattern_fill@2x`.
All three also fail with the published rasterx v0.1.0 fork, with identical
mismatch counts and maximum deltas against the upstream-scanner goldens.
The pattern outputs are byte-identical between fork versions; the gradient
changes only four pixels by one channel level, within the golden tolerance.
These baseline differences must be reviewed when oksvg adopts the fork;
the combined full suite is not yet green. Existing goldens were preserved.
