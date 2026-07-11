#version 410 core
// Ported from geodesic.comp (a GLSL 4.3 compute shader) to a GL 4.1 fragment
// shader so it runs on macOS, which has no compute-shader support. The pixel
// comes from gl_FragCoord instead of gl_GlobalInvocationID, and the result is
// written to FragColor instead of an image2D. The Schwarzschild null-geodesic
// integration is unchanged. `double` was removed (GL 4.1 GLSL has no fp64).

out vec4 FragColor;

uniform vec2  resolution; // render-target size in pixels
uniform float uTime;      // seconds, for animating the accretion disk
uniform mat4  viewProj;   // same matrix as the grid; turns a hit into a depth

layout(std140) uniform Camera {
    vec3 camPos;     float _pad0;
    vec3 camRight;   float _pad1;
    vec3 camUp;      float _pad2;
    vec3 camForward; float _pad3;
    float tanHalfFov;
    float aspect;
    bool  moving;
    int   _pad4;
} cam;

layout(std140) uniform Disk {
    float disk_r1;
    float disk_r2;
    float disk_num;
    float thickness;
};

layout(std140) uniform Objects {
    int   numObjects;
    vec4  objPosRadius[16];
    vec4  objColor[16];
    float mass[16];
};

const float SagA_rs  = 1.269e10;
const float D_LAMBDA = 4e7; // integration step (original 1e7; larger = faster, ~same image)
const float ESCAPE_R = 1e30;

// Hit info captured during traversal.
vec4  objectColor = vec4(0.0);
vec3  hitCenter   = vec3(0.0);
float hitRadius   = 0.0;

struct Ray {
    float x, y, z, r, theta, phi;
    float dr, dtheta, dphi;
    float E, L;
};

Ray initRay(vec3 pos, vec3 dir) {
    Ray ray;
    ray.x = pos.x; ray.y = pos.y; ray.z = pos.z;
    ray.r = length(pos);
    ray.theta = acos(pos.z / ray.r);
    ray.phi = atan(pos.y, pos.x);

    float dx = dir.x, dy = dir.y, dz = dir.z;
    ray.dr     = sin(ray.theta)*cos(ray.phi)*dx + sin(ray.theta)*sin(ray.phi)*dy + cos(ray.theta)*dz;
    ray.dtheta = (cos(ray.theta)*cos(ray.phi)*dx + cos(ray.theta)*sin(ray.phi)*dy - sin(ray.theta)*dz) / ray.r;
    ray.dphi   = (-sin(ray.phi)*dx + cos(ray.phi)*dy) / (ray.r * sin(ray.theta));

    ray.L = ray.r * ray.r * sin(ray.theta) * ray.dphi;
    float f = 1.0 - SagA_rs / ray.r;
    float dt_dL = sqrt((ray.dr*ray.dr)/f + ray.r*ray.r*(ray.dtheta*ray.dtheta + sin(ray.theta)*sin(ray.theta)*ray.dphi*ray.dphi));
    ray.E = f * dt_dL;
    return ray;
}

bool intercept(Ray ray, float rs) {
    return ray.r <= rs;
}

bool interceptObject(Ray ray) {
    vec3 P = vec3(ray.x, ray.y, ray.z);
    for (int i = 0; i < numObjects; ++i) {
        vec3 center = objPosRadius[i].xyz;
        float radius = objPosRadius[i].w;
        if (distance(P, center) <= radius) {
            objectColor = objColor[i];
            hitCenter = center;
            hitRadius = radius;
            return true;
        }
    }
    return false;
}

void geodesicRHS(Ray ray, out vec3 d1, out vec3 d2) {
    float r = ray.r, theta = ray.theta;
    float dr = ray.dr, dtheta = ray.dtheta, dphi = ray.dphi;
    float f = 1.0 - SagA_rs / r;
    float dt_dL = ray.E / f;

    d1 = vec3(dr, dtheta, dphi);
    d2.x = - (SagA_rs / (2.0 * r*r)) * f * dt_dL * dt_dL
         + (SagA_rs / (2.0 * r*r * f)) * dr * dr
         + r * (dtheta*dtheta + sin(theta)*sin(theta)*dphi*dphi);
    d2.y = -2.0*dr*dtheta/r + sin(theta)*cos(theta)*dphi*dphi;
    d2.z = -2.0*dr*dphi/r - 2.0*cos(theta)/(sin(theta)) * dtheta * dphi;
}

void rk4Step(inout Ray ray, float dL) {
    vec3 k1a, k1b;
    geodesicRHS(ray, k1a, k1b);

    ray.r      += dL * k1a.x;
    ray.theta  += dL * k1a.y;
    ray.phi    += dL * k1a.z;
    ray.dr     += dL * k1b.x;
    ray.dtheta += dL * k1b.y;
    ray.dphi   += dL * k1b.z;

    ray.x = ray.r * sin(ray.theta) * cos(ray.phi);
    ray.y = ray.r * sin(ray.theta) * sin(ray.phi);
    ray.z = ray.r * cos(ray.theta);
}

bool crossesEquatorialPlane(vec3 oldPos, vec3 newPos) {
    bool crossed = (oldPos.y * newPos.y < 0.0);
    float r = length(vec2(newPos.x, newPos.z));
    return crossed && (r >= disk_r1 && r <= disk_r2);
}

void main() {
    // gl_FragCoord origin is bottom-left; mirror Y to match the original's
    // top-down image coordinates so the camera orientation is identical.
    float px = gl_FragCoord.x;
    float py = resolution.y - gl_FragCoord.y;
    float u = (2.0 * px / resolution.x - 1.0) * cam.aspect * cam.tanHalfFov;
    float v = (1.0 - 2.0 * py / resolution.y) * cam.tanHalfFov;
    vec3 dir = normalize(u * cam.camRight - v * cam.camUp + cam.camForward);
    Ray ray = initRay(cam.camPos, dir);

    bool hitBlackHole = false;
    bool hitDisk      = false;
    bool hitObject    = false;

    vec3 prevPos = vec3(ray.x, ray.y, ray.z);
    // Beyond escapeR a receding ray is gone for good. It is large enough to
    // reach the background suns at ~4e11 m, while the early-out plus adaptive
    // step below keep the whole thing real-time.
    float escapeR = 6.0e11;
    int steps = 60000;
    float lambda = 0.0;

    for (int i = 0; i < steps; ++i) {
        if (intercept(ray, SagA_rs)) { hitBlackHole = true; break; }

        // Adaptive step: fine near the hole (accurate lensing), large in the
        // nearly-flat far field so rays cheaply cross the wide empty space.
        float dL = D_LAMBDA * clamp(ray.r / 5.0e10, 1.0, 40.0);
        rk4Step(ray, dL);
        lambda += dL;

        vec3 newPos = vec3(ray.x, ray.y, ray.z);
        if (crossesEquatorialPlane(prevPos, newPos)) { hitDisk = true; break; }
        if (interceptObject(ray)) { hitObject = true; break; }
        prevPos = newPos;
        // Early-out: outside everything and moving outward -> never returns.
        if (ray.dr > 0.0 && ray.r > escapeR) break;
        if (ray.r > ESCAPE_R) break;
    }

    vec4 color = vec4(0.0, 0.0, 0.0, 1.0);
    if (hitDisk) {
        vec3 p = vec3(ray.x, ray.y, ray.z);
        float rr = length(vec2(p.x, p.z));               // radius within the disk plane
        float t  = clamp((rr - disk_r1) / (disk_r2 - disk_r1), 0.0, 1.0); // 0=inner, 1=outer
        float ang = atan(p.z, p.x);

        // Keplerian-style differential rotation: inner edge sweeps faster.
        float speed = 8.0 / pow(max(rr / disk_r1, 1.0), 1.5);
        float swirl = 0.5 + 0.5 * sin(ang * 2.0 - uTime * speed + rr * 6.0e-10);
        float bright = mix(1.15, 0.45, t) * (0.45 + 0.7 * swirl);

        // White-hot inner edge fading to deep orange at the rim.
        vec3 base = mix(vec3(1.0, 0.95, 0.65), vec3(1.0, 0.32, 0.06), t);
        color = vec4(base * bright, 1.0);
    } else if (hitBlackHole) {
        color = vec4(0.0, 0.0, 0.0, 1.0);
    } else if (hitObject) {
        vec3 P = vec3(ray.x, ray.y, ray.z);
        vec3 N = normalize(P - hitCenter);
        vec3 V = normalize(cam.camPos - P);
        float ambient = 0.1;
        float diff = max(dot(N, V), 0.0);
        float intensity = ambient + (1.0 - ambient) * diff;
        vec3 shaded = objectColor.rgb * intensity;
        color = vec4(shaded, objectColor.a);
    }

    FragColor = color;

    // Write depth at the actual world hit point so the warped-grid overlay (a
    // later pass sharing viewProj) is occluded by whatever this pixel struck.
    // Background rays stay at the far plane so the grid shows through empty space.
    if (hitDisk || hitBlackHole || hitObject) {
        vec4 clip = viewProj * vec4(ray.x, ray.y, ray.z, 1.0);
        gl_FragDepth = 0.5 * (clip.z / clip.w) + 0.5; // NDC [-1,1] -> window [0,1]
    } else {
        gl_FragDepth = 1.0;
    }
}
