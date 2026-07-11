package main

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Camera is an orbit camera centered on the black hole at the origin.
// Ported directly from the C++ `struct Camera` in black_hole.cpp.
type Camera struct {
	target    mgl32.Vec3
	radius    float32
	minRadius float32
	maxRadius float32

	azimuth   float32
	elevation float32

	orbitSpeed float32
	zoomSpeed  float64

	dragging     bool
	lastX, lastY float64
}

func NewCamera() *Camera {
	return &Camera{
		target:     mgl32.Vec3{0, 0, 0},
		radius:     6.34194e10,
		minRadius:  1e10,
		maxRadius:  1e12,
		azimuth:    0,
		elevation:  float32(math.Pi) / 2,
		orbitSpeed: 0.01,
		zoomSpeed:  25e9,
	}
}

// Position returns the camera's world-space position from its spherical orbit.
func (c *Camera) Position() mgl32.Vec3 {
	el := clampf(c.elevation, 0.01, float32(math.Pi)-0.01)
	return mgl32.Vec3{
		c.radius * sinf(el) * cosf(c.azimuth),
		c.radius * cosf(el),
		c.radius * sinf(el) * sinf(c.azimuth),
	}
}

// Moving reports whether the camera is being dragged this frame.
func (c *Camera) Moving() bool { return c.dragging }

// Basis builds the camera's right/up/forward vectors (looking at the target).
func (c *Camera) Basis() (right, up, forward mgl32.Vec3) {
	pos := c.Position()
	forward = c.target.Sub(pos).Normalize()
	up = mgl32.Vec3{0, 1, 0}
	right = forward.Cross(up).Normalize()
	up = right.Cross(forward)
	return
}

func (c *Camera) orbit(dx, dy float32) {
	c.azimuth += dx * c.orbitSpeed
	c.elevation -= dy * c.orbitSpeed
	c.elevation = clampf(c.elevation, 0.01, float32(math.Pi)-0.01)
}

func (c *Camera) zoom(yoffset float64) {
	c.radius -= float32(yoffset * c.zoomSpeed)
	c.radius = clampf(c.radius, c.minRadius, c.maxRadius)
}

func clampf(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func sinf(x float32) float32 { return float32(math.Sin(float64(x))) }
func cosf(x float32) float32 { return float32(math.Cos(float64(x))) }
