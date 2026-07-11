# CLAUDE.md

Guidance for working in this repo. It's a real-time 3D black-hole renderer
written in Go with OpenGL.

## What this is

A real-time Schwarzschild black-hole raytracer: per-pixel null geodesics are
integrated through curved spacetime to produce gravitational lensing + an
accretion disk, with two orbiting suns and a warped spacetime-grid overlay.

## Build / run / verify

```sh
go build ./...                 # must stay clean (cgo links against system GL/Cocoa)
go vet ./...
go run .                       # opens the window (needs a display session)
go run . -dump out.png         # headless: render ONE frame to PNG, then exit
go run . -frames N             # render N frames then exit (FPS prints to stdout)
```

**Verification without a visible window:** use `-dump <png>` (optionally
`-dumpat <seconds>` to capture a later animated frame), then read the PNG back.
This is the primary way to confirm visual changes. Run the binary in the
background and poll — a heavy shader frame can take a while, and macOS has no
`timeout`.

## Architecture

- `main.go` — `runtime.LockOSThread()` (required), GL 4.1 core context, GLFW
  window/input callbacks, the per-frame loop, CLI flags.
- `engine.go` — all OpenGL state. Three render passes per frame: (1) geodesic
  fragment shader → low-res FBO (`renderWidth`×`renderHeight` = 200×150),
  (2) upscale to the window, (3) warped grid overlay. Also the UBO uploads.
- `camera.go` — orbit camera; spherical `Position()` and `Basis()` (right/up/forward).
- `scene.go` — `Object`s (black hole + suns) and `stepGravity` (symplectic Euler).
- `shaders/` — embedded via `//go:embed` (see `assets.go`).

## Hard constraints — do not regress these

- **macOS = OpenGL 4.1 core, no compute shaders.** The geodesic integrator MUST
  stay a fragment shader (`shaders/geodesic.frag`, `#version 410 core`). Never
  reintroduce `#version 430`, `image2D`/`imageStore`, `local_size`, or `glDispatchCompute`.
- **No `double` in GLSL.** GL 4.1 has no fp64. Keep everything `float` in shaders.
- **std140 UBO layout must match byte-for-byte** between the Go upload
  (`engine.go`: `uploadCameraUBO`/`uploadDiskUBO`/`uploadObjectsUBO`) and the
  shader's `layout(std140)` blocks. A single wrong pad silently corrupts the
  image. `vec3` is 16-byte aligned (pad after each); `bool` occupies a 4-byte int
  slot; the objects block keeps the original's tight `float mass[16]` tail.
  Binding points: Camera=1, Disk=2, Objects=3.
- **GL calls stay on the main/locked thread.** Don't move rendering or GLFW calls
  to a goroutine.
- **A VAO must be bound** for draws in core profile (`emptyVAO` for the fullscreen
  triangle).

## Performance model (why the shader looks the way it does)

The naive port ran ~6 FPS and froze the desktop: 60 000 integration steps for
every ray (including background) in one giant draw call. Realtime relies on,
in `geodesic.frag`'s main loop:

- **Early-out**: `if (ray.dr > 0.0 && ray.r > escapeR) break;`
- **Adaptive step**: `dL = D_LAMBDA * clamp(ray.r / 5.0e10, 1.0, 40.0)` — fine near
  the hole, coarse in the flat far field (lets rays reach the suns at 4e11 m cheaply).
- `escapeR = 6.0e11` is sized to still reach the suns; lowering it drops them.

If you change step size, escape radius, or resolution, re-dump a frame and
eyeball the disk/lensing — bigger steps can alias the disk or skip thin features.

## Conventions

- Match the surrounding Go style; keep shader math close to the original's form so
  it stays comparable to the C++ source.
- World units are meters at astrophysical scale (1e10–1e11). Float32 just covers
  this; be wary of precision if rescaling.
- The black hole is fixed at the origin (the metric assumes it). `stepGravity`
  treats it as `Static` — never let gravity move it.
