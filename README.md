# black_hole (Go)

A real-time 3D renderer, written in Go with OpenGL: a Schwarzschild black hole
with gravitational lensing, an animated accretion disk, two orbiting suns, and a
warped spacetime grid.

macOS native OpenGL caps at 4.1 and has no compute shaders, so the geodesic
integrator runs as a **GL 4.1 fragment shader** (`shaders/geodesic.frag`)
rendered to a low-res offscreen target and upscaled — runs natively on Apple
Silicon.

![black hole](docs/preview.png)

## Requirements

- Go 1.21+ (uses `//go:embed`)
- A C compiler (`clang` / Xcode command-line tools) — the go-gl bindings use cgo
- A real display/window session (GLFW needs one; the `-dump` flag works headless)

## Run

```sh
go run .                              # default tilted close-up
go run . -radius 3e11 -azim 2.6       # zoomed out, a sun in frame
go run . -gravity                     # start with the suns orbiting
go run . -elev 1.5708                 # edge-on (original default, pi/2)
go run . -dump out.png                # render one frame to PNG and exit (headless)
go run . -frames 180                  # render N frames then exit (benchmarking)
```

Flags: `-elev`/`-azim` starting angles, `-radius` starting zoom, `-gravity` start
with gravity on, `-dump`/`-dumpat`/`-frames` for headless capture.

The accretion disk rotates on its own (time-animated, Keplerian differential
spin). Two suns orbit the hole in the background (like the original) — but the
default view is zoomed in close, so **scroll out** (or pass `-radius 3e11`) to see
them, and press **G** to set them orbiting.

## Controls

- **Left-drag** — orbit the camera
- **Scroll** — zoom in/out
- **G** — toggle Newtonian gravity (the orbiting suns)
- **Esc** — quit

## Project structure

```
main.go            window/context (GL 4.1 core), main loop, input, flags
engine.go          GL state: programs, UBOs, FBO, warped grid, the 3 render passes
camera.go          orbit camera (spherical position, basis vectors)
scene.go           objects (black hole + suns) and the N-body gravity step
glutil.go          shader compile/link + UBO helpers
assets.go          //go:embed of the shader sources
shaders/
  quad.vert        fullscreen triangle (gl_VertexID, no VBO)
  geodesic.frag    the raytracer: Schwarzschild null-geodesic RK-style integrator
  screen.frag      upscales the low-res render to the window
  grid.vert/.frag  warped spacetime grid overlay
```

Each frame runs three passes: geodesic raytrace → low-res FBO, upscale to the
window, then the warped grid on top.

## Stack

`go-gl/gl/v4.1-core` · `go-gl/glfw/v3.3` · `go-gl/mathgl/mgl32`.

## Performance notes

The original integrates 60 000 steps for *every* ray, including empty background,
which on a single draw call stalls the GPU (and the macOS compositor). Three
changes make it real-time:

- **Early-out** — once a ray is outside everything and moving outward it can never
  return, so integration stops.
- **Adaptive step** — fine near the hole (accurate lensing), large in the
  nearly-flat far field, so rays cheaply cross the wide empty space to the suns.
- **Larger base step** `D_LAMBDA = 4e7` (original `1e7`) — ~same image, fewer steps.

Result: ~30–50 FPS at the 200×150 internal resolution (vs. ~6 FPS for a naive
port), upscaled to the 800×600 window.
