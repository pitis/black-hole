package main

import _ "embed"

//go:embed shaders/quad.vert
var quadVertSrc string

//go:embed shaders/screen.frag
var screenFragSrc string

//go:embed shaders/geodesic.frag
var geodesicFragSrc string

//go:embed shaders/grid.vert
var gridVertSrc string

//go:embed shaders/grid.frag
var gridFragSrc string
