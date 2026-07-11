package main

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

const (
	gravG    = 6.67430e-11
	cLight   = 299792458.0
	sagaMass = 8.54e36 // Sagittarius A* mass (kg)
)

// sagaRs is the Schwarzschild radius of the central black hole.
var sagaRs = 2.0 * gravG * sagaMass / (cLight * cLight) // ~1.2685e10 m

// Object is a sphere in the scene. The central black hole is Static (it is the
// fixed gravity source and the shader's geodesics assume it sits at the origin);
// the suns are dynamic. Mirrors the C++ `struct ObjectData`.
type Object struct {
	Pos      mgl32.Vec3
	Radius   float32
	Color    mgl32.Vec4
	Mass     float64
	Velocity mgl32.Vec3
	Static   bool
}

// sunOrbitR is the orbit radius of the two background suns (as in the original).
const sunOrbitR = 4.0e11

func defaultObjects() []Object {
	// Tangential speed for a roughly circular orbit: v = sqrt(G*M/r).
	v := float32(math.Sqrt(gravG * sagaMass / sunOrbitR))
	return []Object{
		// Central black hole: fixed at the origin, drives the grid warp.
		{Pos: mgl32.Vec3{0, 0, 0}, Radius: float32(sagaRs), Color: mgl32.Vec4{0, 0, 0, 1}, Mass: sagaMass, Static: true},
		// Two suns, orbiting the hole counter-clockwise in the x-z plane when
		// gravity is on (matching the colored spheres in the original).
		{Pos: mgl32.Vec3{sunOrbitR, 0, 0}, Radius: 4e10, Color: mgl32.Vec4{1, 1, 0, 1}, Mass: 1.98892e30, Velocity: mgl32.Vec3{0, 0, v}},
		{Pos: mgl32.Vec3{0, 0, sunOrbitR}, Radius: 4e10, Color: mgl32.Vec4{1, 0, 0, 1}, Mass: 1.98892e30, Velocity: mgl32.Vec3{-v, 0, 0}},
	}
}

// stepGravity advances the dynamic objects under Newtonian gravity using
// symplectic (semi-implicit) Euler, which keeps orbits stable. Static bodies
// exert force but do not move. Run only while gravity is enabled.
func stepGravity(objs []Object, dt float64) {
	acc := make([]mgl32.Vec3, len(objs))
	for i := range objs {
		if objs[i].Static {
			continue
		}
		for j := range objs {
			if i == j {
				continue
			}
			d := objs[j].Pos.Sub(objs[i].Pos)
			dist := float64(d.Len())
			if dist <= 0 {
				continue
			}
			dir := d.Mul(float32(1.0 / dist))
			a := gravG * objs[j].Mass / (dist * dist) // acceleration on body i
			acc[i] = acc[i].Add(dir.Mul(float32(a * dt)))
		}
	}
	for i := range objs {
		if objs[i].Static {
			continue
		}
		objs[i].Velocity = objs[i].Velocity.Add(acc[i])
		objs[i].Pos = objs[i].Pos.Add(objs[i].Velocity.Mul(float32(dt)))
	}
}
