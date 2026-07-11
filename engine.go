package main

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"

	"github.com/go-gl/gl/v4.1-core/gl"
	"github.com/go-gl/mathgl/mgl32"
)

const (
	bindingCamera  = 1
	bindingDisk    = 2
	bindingObjects = 3

	cameraUBOSize  = 80  // std140: 4*(vec3+pad) + 4 scalars
	diskUBOSize    = 16  // 4 floats
	objectsUBOSize = 592 // int+pad(16) + posRadius[16](256) + color[16](256) + mass[16](64)

	maxObjects = 16

	gridSize    = 25
	gridSpacing = 1e10
)

// Engine owns all OpenGL state: programs, the low-res render target, UBOs, and
// the warped-grid mesh.
type Engine struct {
	geoProg    uint32
	screenProg uint32
	gridProg   uint32

	emptyVAO uint32 // for the gl_VertexID fullscreen triangle

	fbo      uint32
	fboTex   uint32
	depthTex uint32

	cameraUBO  uint32
	diskUBO    uint32
	objectsUBO uint32

	gridVAO, gridVBO, gridEBO uint32
	gridIndexCount            int32

	resolutionLoc int32
	timeLoc       int32
	geoVPLoc      int32
	gridVPLoc     int32
}

func NewEngine() (*Engine, error) {
	e := &Engine{}
	var err error

	if e.geoProg, err = newProgram(quadVertSrc, geodesicFragSrc); err != nil {
		return nil, fmt.Errorf("geodesic program: %w", err)
	}
	if e.screenProg, err = newProgram(quadVertSrc, screenFragSrc); err != nil {
		return nil, fmt.Errorf("screen program: %w", err)
	}
	if e.gridProg, err = newProgram(gridVertSrc, gridFragSrc); err != nil {
		return nil, fmt.Errorf("grid program: %w", err)
	}

	gl.GenVertexArrays(1, &e.emptyVAO)

	// Wire UBO blocks in the geodesic program to their binding points.
	bindUniformBlock(e.geoProg, "Camera", bindingCamera)
	bindUniformBlock(e.geoProg, "Disk", bindingDisk)
	bindUniformBlock(e.geoProg, "Objects", bindingObjects)

	e.cameraUBO = makeUBO(bindingCamera, cameraUBOSize)
	e.diskUBO = makeUBO(bindingDisk, diskUBOSize)
	e.objectsUBO = makeUBO(bindingObjects, objectsUBOSize)

	e.resolutionLoc = gl.GetUniformLocation(e.geoProg, gl.Str("resolution\x00"))
	e.timeLoc = gl.GetUniformLocation(e.geoProg, gl.Str("uTime\x00"))
	e.geoVPLoc = gl.GetUniformLocation(e.geoProg, gl.Str("viewProj\x00"))
	e.gridVPLoc = gl.GetUniformLocation(e.gridProg, gl.Str("viewProj\x00"))

	gl.UseProgram(e.screenProg)
	gl.Uniform1i(gl.GetUniformLocation(e.screenProg, gl.Str("screenTexture\x00")), 0)
	gl.Uniform1i(gl.GetUniformLocation(e.screenProg, gl.Str("depthTexture\x00")), 1)

	e.createFBO()
	e.createGridBuffers()
	return e, nil
}

func (e *Engine) createFBO() {
	gl.GenFramebuffers(1, &e.fbo)
	gl.BindFramebuffer(gl.FRAMEBUFFER, e.fbo)

	gl.GenTextures(1, &e.fboTex)
	gl.BindTexture(gl.TEXTURE_2D, e.fboTex)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, renderWidth, renderHeight, 0, gl.RGBA, gl.UNSIGNED_BYTE, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, e.fboTex, 0)

	// Depth attachment as a texture so the upscale pass can sample it and rebuild
	// the depth buffer at window resolution (used to occlude the grid overlay).
	gl.GenTextures(1, &e.depthTex)
	gl.BindTexture(gl.TEXTURE_2D, e.depthTex)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.DEPTH_COMPONENT24, renderWidth, renderHeight, 0, gl.DEPTH_COMPONENT, gl.FLOAT, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.TEXTURE_2D, e.depthTex, 0)

	if status := gl.CheckFramebufferStatus(gl.FRAMEBUFFER); status != gl.FRAMEBUFFER_COMPLETE {
		panic(fmt.Sprintf("framebuffer incomplete: 0x%x", status))
	}
	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
}

func (e *Engine) createGridBuffers() {
	gl.GenVertexArrays(1, &e.gridVAO)
	gl.GenBuffers(1, &e.gridVBO)
	gl.GenBuffers(1, &e.gridEBO)

	gl.BindVertexArray(e.gridVAO)
	gl.BindBuffer(gl.ARRAY_BUFFER, e.gridVBO)
	gl.VertexAttribPointer(0, 3, gl.FLOAT, false, 3*4, nil)
	gl.EnableVertexAttribArray(0)
	gl.BindVertexArray(0)
}

func put3(buf []float32, off int, v mgl32.Vec3) {
	buf[off] = v[0]
	buf[off+1] = v[1]
	buf[off+2] = v[2]
}

func (e *Engine) uploadCameraUBO(cam *Camera) {
	right, up, fwd := cam.Basis()
	pos := cam.Position()

	buf := make([]float32, cameraUBOSize/4)
	put3(buf, 0, pos)   // + pad at 3
	put3(buf, 4, right) // + pad at 7
	put3(buf, 8, up)    // + pad at 11
	put3(buf, 12, fwd)  // + pad at 15
	buf[16] = float32(math.Tan(float64(mgl32.DegToRad(60.0 * 0.5))))
	buf[17] = float32(windowWidth) / float32(windowHeight)
	if cam.Moving() { // std140 bool reads the 4-byte slot as an int (nonzero = true)
		buf[18] = 1
	}

	gl.BindBuffer(gl.UNIFORM_BUFFER, e.cameraUBO)
	gl.BufferSubData(gl.UNIFORM_BUFFER, 0, len(buf)*4, gl.Ptr(buf))
}

func (e *Engine) uploadDiskUBO() {
	r1 := float32(sagaRs) * 2.2 // inner radius, just outside the horizon
	r2 := float32(sagaRs) * 5.2 // outer radius
	buf := []float32{r1, r2, 2.0, 1e9}
	gl.BindBuffer(gl.UNIFORM_BUFFER, e.diskUBO)
	gl.BufferSubData(gl.UNIFORM_BUFFER, 0, len(buf)*4, gl.Ptr(buf))
}

func (e *Engine) uploadObjectsUBO(objs []Object) {
	buf := make([]float32, objectsUBOSize/4) // 148 floats
	n := len(objs)
	if n > maxObjects {
		n = maxObjects
	}
	buf[0] = math.Float32frombits(uint32(n)) // int numObjects in the first 4 bytes
	const posBase = 4                        // floats: after int+3 pad
	const colBase = posBase + maxObjects*4   // 68
	const massBase = colBase + maxObjects*4  // 132
	for i := 0; i < n; i++ {
		o := objs[i]
		p := posBase + i*4
		buf[p] = o.Pos[0]
		buf[p+1] = o.Pos[1]
		buf[p+2] = o.Pos[2]
		buf[p+3] = o.Radius
		c := colBase + i*4
		buf[c] = o.Color[0]
		buf[c+1] = o.Color[1]
		buf[c+2] = o.Color[2]
		buf[c+3] = o.Color[3]
		buf[massBase+i] = float32(o.Mass)
	}
	gl.BindBuffer(gl.UNIFORM_BUFFER, e.objectsUBO)
	gl.BufferSubData(gl.UNIFORM_BUFFER, 0, len(buf)*4, gl.Ptr(buf))
}

// generateGrid rebuilds the warped spacetime grid mesh on the CPU and uploads
// it. The Y displacement follows the Flamm-paraboloid embedding used in the
// original (deltaY = 2*sqrt(rs*(dist-rs))).
func (e *Engine) generateGrid(objs []Object) {
	const n = gridSize + 1
	vertices := make([]float32, 0, n*n*3)
	for z := 0; z <= gridSize; z++ {
		for x := 0; x <= gridSize; x++ {
			worldX := float32(x-gridSize/2) * gridSpacing
			worldZ := float32(z-gridSize/2) * gridSpacing
			y := float32(0)
			for _, obj := range objs {
				rs := 2.0 * gravG * obj.Mass / (cLight * cLight)
				dx := float64(worldX - obj.Pos[0])
				dz := float64(worldZ - obj.Pos[2])
				dist := math.Sqrt(dx*dx + dz*dz)
				if dist > rs {
					deltaY := 2.0 * math.Sqrt(rs*(dist-rs))
					y += float32(deltaY) - 3e10
				} else {
					y += 2.0*float32(rs) - 3e10
				}
			}
			vertices = append(vertices, worldX, y, worldZ)
		}
	}

	if e.gridIndexCount == 0 {
		indices := make([]uint32, 0, gridSize*gridSize*4)
		for z := 0; z < gridSize; z++ {
			for x := 0; x < gridSize; x++ {
				i := uint32(z*(gridSize+1) + x)
				indices = append(indices, i, i+1, i, i+uint32(gridSize)+1)
			}
		}
		gl.BindVertexArray(e.gridVAO)
		gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, e.gridEBO)
		gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, len(indices)*4, gl.Ptr(indices), gl.STATIC_DRAW)
		gl.BindVertexArray(0)
		e.gridIndexCount = int32(len(indices))
	}

	gl.BindBuffer(gl.ARRAY_BUFFER, e.gridVBO)
	gl.BufferData(gl.ARRAY_BUFFER, len(vertices)*4, gl.Ptr(vertices), gl.DYNAMIC_DRAW)
}

func (e *Engine) drawGrid(viewProj mgl32.Mat4) {
	gl.UseProgram(e.gridProg)
	gl.UniformMatrix4fv(e.gridVPLoc, 1, false, &viewProj[0])
	gl.BindVertexArray(e.gridVAO)
	gl.DrawElements(gl.LINES, e.gridIndexCount, gl.UNSIGNED_INT, nil)
	gl.BindVertexArray(0)
}

// renderFrame runs the three passes: geodesic -> low-res FBO, upscale to the
// window, then the warped grid on top.
func (e *Engine) renderFrame(cam *Camera, objs []Object, fbWidth, fbHeight int32, t float32) {
	gl.UseProgram(e.geoProg)
	e.uploadCameraUBO(cam)
	e.uploadDiskUBO()
	e.uploadObjectsUBO(objs)

	// The geodesic pass writes gl_FragDepth and the grid pass tests against it,
	// so both must use the identical view-projection matrix.
	view := mgl32.LookAtV(cam.Position(), cam.target, mgl32.Vec3{0, 1, 0})
	proj := mgl32.Perspective(mgl32.DegToRad(60), float32(windowWidth)/float32(windowHeight), 1e9, 1e14)
	viewProj := proj.Mul4(view)

	// Pass 1: ray-traced black hole into the low-res FBO. Depth is written (per
	// ray hit) so the grid can later be occluded by the hole/disk/suns.
	gl.BindFramebuffer(gl.FRAMEBUFFER, e.fbo)
	gl.Viewport(0, 0, renderWidth, renderHeight)
	gl.UseProgram(e.geoProg)
	gl.Uniform2f(e.resolutionLoc, float32(renderWidth), float32(renderHeight))
	gl.Uniform1f(e.timeLoc, t)
	gl.UniformMatrix4fv(e.geoVPLoc, 1, false, &viewProj[0])
	gl.Enable(gl.DEPTH_TEST)
	gl.DepthMask(true)
	gl.DepthFunc(gl.ALWAYS)
	gl.ClearColor(0, 0, 0, 1)
	gl.Clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
	gl.BindVertexArray(e.emptyVAO)
	gl.DrawArrays(gl.TRIANGLES, 0, 3)

	// Pass 2: upscale onto the window, rebuilding the depth buffer from the FBO
	// depth texture (GL_ALWAYS so the sampled gl_FragDepth always writes).
	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
	gl.Viewport(0, 0, fbWidth, fbHeight)
	gl.ClearColor(0, 0, 0, 1)
	gl.Clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
	gl.UseProgram(e.screenProg)
	gl.ActiveTexture(gl.TEXTURE0)
	gl.BindTexture(gl.TEXTURE_2D, e.fboTex)
	gl.ActiveTexture(gl.TEXTURE1)
	gl.BindTexture(gl.TEXTURE_2D, e.depthTex)
	gl.Enable(gl.DEPTH_TEST)
	gl.DepthMask(true)
	gl.DepthFunc(gl.ALWAYS)
	gl.BindVertexArray(e.emptyVAO)
	gl.DrawArrays(gl.TRIANGLES, 0, 3)

	// Pass 3: warped grid overlay, depth-tested against the reconstructed scene
	// depth so lines behind the hole/disk/suns are occluded.
	e.generateGrid(objs)
	gl.Enable(gl.DEPTH_TEST)
	gl.DepthMask(true)
	gl.DepthFunc(gl.LESS)
	e.drawGrid(viewProj)
}

// dumpFBO reads the low-res render target and writes it as a PNG (for headless
// smoke-testing without a visible window).
func (e *Engine) dumpFBO(path string) error {
	pixels := make([]byte, renderWidth*renderHeight*4)
	gl.BindFramebuffer(gl.FRAMEBUFFER, e.fbo)
	gl.ReadPixels(0, 0, renderWidth, renderHeight, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(pixels))
	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)

	img := image.NewNRGBA(image.Rect(0, 0, renderWidth, renderHeight))
	for y := 0; y < renderHeight; y++ {
		src := (renderHeight - 1 - y) * renderWidth * 4 // flip: GL is bottom-up
		copy(img.Pix[y*renderWidth*4:], pixels[src:src+renderWidth*4])
	}

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

// dumpDefault reads the window (default framebuffer) and writes it as a PNG.
// Unlike dumpFBO this includes the grid overlay (drawn in pass 3), so it is the
// way to verify grid occlusion headlessly. Call before SwapBuffers.
func (e *Engine) dumpDefault(path string, fbWidth, fbHeight int32) error {
	w, h := int(fbWidth), int(fbHeight)
	pixels := make([]byte, w*h*4)
	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
	gl.ReadBuffer(gl.BACK)
	gl.ReadPixels(0, 0, fbWidth, fbHeight, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(pixels))

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		src := (h - 1 - y) * w * 4 // flip: GL is bottom-up
		copy(img.Pix[y*w*4:], pixels[src:src+w*4])
	}

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
