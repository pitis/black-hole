#version 410 core
// Upscales the low-res geodesic render onto the window.
in vec2 vUV;
out vec4 FragColor;
uniform sampler2D screenTexture;
uniform sampler2D depthTexture; // low-res scene depth, rebuilt at window res
void main() {
    FragColor = texture(screenTexture, vUV);
    // Carry the ray-traced depth into the window depth buffer so the grid
    // overlay (next pass) is occluded by the hole/disk/suns.
    gl_FragDepth = texture(depthTexture, vUV).r;
}
