package main

import (
	"flag"
	"fmt"
	"log"
	"runtime"
	"time"

	"github.com/go-gl/gl/v4.1-core/gl"
	"github.com/go-gl/glfw/v3.3/glfw"
)

const (
	windowWidth  = 800
	windowHeight = 600
	renderWidth  = 200 // low-res ray-trace target, upscaled to the window
	renderHeight = 150

	gravityDT = 300 // seconds per gravity step (only while gravity is enabled)
)

func init() {
	// OpenGL must be driven from a single, fixed OS thread.
	runtime.LockOSThread()
}

func main() {
	frames := flag.Int("frames", 0, "render N frames then exit (0 = run until window closed)")
	dump := flag.String("dump", "", "after the first frame, write the low-res render to this PNG and exit")
	dumpWin := flag.String("dumpwin", "", "like -dump but capture the window (includes the grid overlay) and exit")
	dumpAt := flag.Float64("dumpat", 0, "with -dump/-dumpwin, wait until this clock time (s) before dumping")
	elev := flag.Float64("elev", 1.2, "starting camera elevation in radians (pi/2 = edge-on)")
	azim := flag.Float64("azim", 0, "starting camera azimuth in radians")
	radius := flag.Float64("radius", 0, "starting camera distance in meters (0 = default ~6.3e10)")
	gravityStart := flag.Bool("gravity", false, "start with gravity (orbiting suns) enabled")
	flag.Parse()

	if err := glfw.Init(); err != nil {
		log.Fatalf("glfw init: %v", err)
	}
	defer glfw.Terminate()

	// macOS tops out at OpenGL 4.1 core; these hints request exactly that.
	glfw.WindowHint(glfw.ContextVersionMajor, 4)
	glfw.WindowHint(glfw.ContextVersionMinor, 1)
	glfw.WindowHint(glfw.OpenGLProfile, glfw.OpenGLCoreProfile)
	glfw.WindowHint(glfw.OpenGLForwardCompatible, glfw.True)

	window, err := glfw.CreateWindow(windowWidth, windowHeight, "Black Hole (Go)", nil, nil)
	if err != nil {
		log.Fatalf("create window: %v", err)
	}
	window.MakeContextCurrent()
	glfw.SwapInterval(1)

	if err := gl.Init(); err != nil {
		log.Fatalf("gl init: %v", err)
	}
	log.Printf("OpenGL %s", gl.GoStr(gl.GetString(gl.VERSION)))

	camera := NewCamera()
	if *elev != 0 {
		camera.elevation = float32(*elev)
	}
	camera.azimuth = float32(*azim)
	if *radius != 0 {
		camera.radius = clampf(float32(*radius), camera.minRadius, camera.maxRadius)
	}
	objects := defaultObjects()
	gravityOn := *gravityStart

	setupInput(window, camera, &gravityOn)

	engine, err := NewEngine()
	if err != nil {
		log.Fatalf("engine: %v", err)
	}

	lastReport := time.Now()
	frameCount := 0
	rendered := 0

	for !window.ShouldClose() {
		if gravityOn {
			stepGravity(objects, gravityDT)
		}

		fbW, fbH := window.GetFramebufferSize()
		engine.renderFrame(camera, objects, int32(fbW), int32(fbH), float32(glfw.GetTime()))

		if *dump != "" && glfw.GetTime() >= *dumpAt {
			if err := engine.dumpFBO(*dump); err != nil {
				log.Fatalf("dump: %v", err)
			}
			log.Printf("wrote %s at t=%.2f", *dump, glfw.GetTime())
			return
		}

		if *dumpWin != "" && glfw.GetTime() >= *dumpAt {
			if err := engine.dumpDefault(*dumpWin, int32(fbW), int32(fbH)); err != nil {
				log.Fatalf("dumpwin: %v", err)
			}
			log.Printf("wrote %s at t=%.2f", *dumpWin, glfw.GetTime())
			return
		}

		window.SwapBuffers()
		glfw.PollEvents()

		rendered++
		if *frames > 0 && rendered >= *frames {
			return
		}

		frameCount++
		if now := time.Now(); now.Sub(lastReport) >= time.Second {
			fmt.Printf("[INFO] %d FPS\n", frameCount)
			frameCount = 0
			lastReport = now
		}
	}
}

func setupInput(window *glfw.Window, cam *Camera, gravityOn *bool) {
	window.SetMouseButtonCallback(func(w *glfw.Window, button glfw.MouseButton, action glfw.Action, mods glfw.ModifierKey) {
		if button == glfw.MouseButtonLeft || button == glfw.MouseButtonMiddle {
			if action == glfw.Press {
				cam.dragging = true
				cam.lastX, cam.lastY = w.GetCursorPos()
			} else if action == glfw.Release {
				cam.dragging = false
			}
		}
	})

	window.SetCursorPosCallback(func(w *glfw.Window, x, y float64) {
		if cam.dragging {
			dx := float32(x - cam.lastX)
			dy := float32(y - cam.lastY)
			cam.orbit(dx, dy)
		}
		cam.lastX, cam.lastY = x, y
	})

	window.SetScrollCallback(func(w *glfw.Window, xoff, yoff float64) {
		cam.zoom(yoff)
	})

	window.SetKeyCallback(func(w *glfw.Window, key glfw.Key, scancode int, action glfw.Action, mods glfw.ModifierKey) {
		if action != glfw.Press {
			return
		}
		switch key {
		case glfw.KeyG:
			*gravityOn = !*gravityOn
			state := "OFF"
			if *gravityOn {
				state = "ON"
			}
			fmt.Printf("[INFO] Gravity turned %s\n", state)
		case glfw.KeyEscape:
			w.SetShouldClose(true)
		}
	})
}
