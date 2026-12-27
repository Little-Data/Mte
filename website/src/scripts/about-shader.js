// MTE About Page — High-Performance Cinema WebGL GLSL Shader
// "Interstellar Log-Polar Hyperspace Warp"
// Ultra-fast O(1)-per-layer analytical shader (7 prime-sector log-polar streams, zero neighbor loops):
// - True perspective streak elongation via log(r) depth streaming (pinpoints at center -> needles at edge)
// - 7 prime sector counts + golden-angle rotations + per-star randomized phase/length/tint (zero grid look)
// - Smooth exponential head & tapered tail (zero hard cutoffs, locked 60/120fps)
// - Pointer-steered heading, offscreen auto-pause & dual Light/Dark palettes

const VERT_SRC = `
attribute vec2 a_pos;
varying vec2 v_uv;
void main() {
  v_uv = a_pos * 0.5 + 0.5;
  gl_Position = vec4(a_pos, 0.0, 1.0);
}
`;

const INTERSTELLAR_FAST_FRAG_SRC = `
precision highp float;

varying vec2 v_uv;
uniform vec2 u_res;
uniform float u_time;
uniform vec2 u_mouse;
uniform float u_theme;
uniform float u_scroll;

const float TAU = 6.28318530718;

float hash12(vec2 p) {
  vec3 p3 = fract(vec3(p.xyx) * 0.1031);
  p3 += dot(p3, p3.yzx + 33.33);
  return fract((p3.x + p3.y) * p3.z);
}

vec2 hash22(vec2 p) {
  vec3 p3 = fract(vec3(p.xyx) * vec3(0.1031, 0.1030, 0.0973));
  p3 += dot(p3, p3.yzx + 33.33);
  return fract((p3.xx + p3.yz) * p3.zy);
}

// Smooth, restrained cosmic color cycle (cobalt -> aurora cyan -> nebula violet -> soft horizon gold-blue)
vec3 cosmicPalette(float phase) {
  vec3 a = vec3(0.28, 0.44, 0.78);
  vec3 b = vec3(0.26, 0.24, 0.20);
  vec3 c = vec3(1.0, 1.0, 1.0);
  vec3 d = vec3(0.56, 0.22, 0.04);
  return clamp(a + b * cos(TAU * (c * phase + d)), 0.05, 1.0);
}

// Single O(1) log-polar hyperspace star stream (zero neighbor loops)
vec3 warpStream(
  float r,
  float lr,
  float angle,
  float t,
  float sectors,
  float radialFreq,
  float speed,
  float rotOffset,
  float seed,
  float pixelSize,
  float colorPhase
) {
  // Seamless wrapped sector coordinate
  float u = fract((angle + rotOffset) / TAU + 2.0);
  float secF = u * sectors;
  float secId = floor(secF);
  float secLocal = fract(secF) - 0.5;

  // Per-sector random speed & phase break all radial ring alignment
  vec2 secRnd = hash22(vec2(secId, seed));
  float secSpeed = speed * (0.72 + 0.62 * secRnd.x);
  float stream = lr * radialFreq - t * secSpeed + secRnd.y * 13.7;
  float ringId = floor(stream);
  float ringLocal = fract(stream);

  // Per-star random properties (unique for every passing star)
  vec2 starRnd = hash22(vec2(secId + ringId * 37.3, seed * 1.91 + ringId * 0.73));
  float starRnd3 = hash12(vec2(secId * 1.7 + seed, ringId * 2.31));

  // Keep a rich, natural density (~78% active cells)
  if (starRnd3 < 0.22) return vec3(0.0);

  // Random angular jitter strictly inside sector (safe margin)
  float angJitter = (starRnd.x - 0.5) * 0.72;
  float angDist = abs(secLocal - angJitter) * (TAU / sectors) * r;

  // Leading star head & trailing tail strictly inside [0.06, 0.90] (zero cell clipping)
  float headPos = 0.54 + 0.34 * starRnd.y;
  float streakLen = (0.18 + 0.30 * starRnd3) * smoothstep(0.02, 0.35, r);
  float tailPos = max(0.05, headPos - streakLen);

  // Smooth tapered streak profile along the ray
  float along = (ringLocal - tailPos) / max(headPos - tailPos, 0.001);
  float tailMask = smoothstep(0.0, 0.88, along) * smoothstep(1.06, 0.88, along);
  float trail = pow(clamp(along, 0.0, 1.0), 1.8) * tailMask;

  // Crisp leading star head (stays round near center & sharp at edges)
  float headSigma = clamp(0.015 / max(r, 0.07), 0.018, 0.095);
  float head = exp(-pow((ringLocal - headPos) / headSigma, 2.0));

  // Sub-pixel crisp perpendicular beam width
  float beamW = max(pixelSize * 0.85, (0.00055 + 0.00125 * smoothstep(0.05, 0.95, r)) * (0.65 + 0.7 * starRnd3));
  float beamCore = exp(-pow(angDist / beamW, 2.0));
  float beamGlow = exp(-angDist / (beamW * 3.8)) * 0.22;

  // Center horizon fade-in + varied stellar brightness
  float centerFade = smoothstep(0.025, 0.16, r);
  float brightness = (0.35 + 0.95 * pow(starRnd.x, 1.45)) * centerFade;
  float intensity = (trail * 0.85 + head * 1.15) * (beamCore + beamGlow) * brightness;

  // Dynamic cosmic stellar palette drifting harmoniously with time + per-star hue offset
  vec3 palA = cosmicPalette(colorPhase + starRnd.y * 0.24);
  vec3 palB = cosmicPalette(colorPhase + 0.18 + starRnd3 * 0.22);
  vec3 cIce = vec3(0.84, 0.94, 1.0);

  vec3 col = mix(palA, palB, starRnd.y);
  col = mix(col, cIce, smoothstep(0.55, 0.96, starRnd3) * 0.55);
  col = mix(col, vec3(0.96, 0.99, 1.0), clamp(head * 0.65, 0.0, 0.80));

  return col * intensity;
}

void main() {
  vec2 uv = v_uv;
  float aspect = u_res.x / max(u_res.y, 1.0);
  float pixelSize = 1.0 / max(u_res.y, 1.0);

  // Vanishing point steered smoothly by pointer & subtle scroll parallax
  vec2 steer = (u_mouse - vec2(0.5, 0.62)) * 0.095;
  vec2 vanish = vec2(0.5, 0.62) + steer + vec2(0.0, u_scroll * 0.07);
  vec2 p = (uv - vanish) * vec2(aspect, 1.0);

  float r = length(p);
  float lr = log(max(r, 0.008));
  float angle = atan(p.y, p.x);
  float t = u_time;

  // Slow, hypnotic cosmic hue phase (full cycle ~26s + gentle pointer & spatial offset)
  float colorPhase = fract(t * 0.038 + (u_mouse.x - 0.5) * 0.12);

  // 7 prime-sector log-polar layers: refined, whisper-subtle interstellar motion
  vec3 stars = vec3(0.0);
  stars += warpStream(r, lr, angle, t,  47.0, 1.45, 0.54, 0.000,  1.3, pixelSize, colorPhase) * 0.75;
  stars += warpStream(r, lr, angle, t,  59.0, 1.75, 0.68, 2.400,  4.7, pixelSize, colorPhase + 0.05) * 0.68;
  stars += warpStream(r, lr, angle, t,  71.0, 2.05, 0.84, 4.800,  8.9, pixelSize, colorPhase + 0.10) * 0.60;
  stars += warpStream(r, lr, angle, t,  83.0, 1.60, 0.46, 0.917, 13.1, pixelSize, colorPhase + 0.15) * 0.64;
  stars += warpStream(r, lr, angle, t,  97.0, 2.30, 0.96, 3.317, 18.7, pixelSize, colorPhase + 0.20) * 0.50;
  stars += warpStream(r, lr, angle, t, 113.0, 1.90, 0.62, 5.717, 24.3, pixelSize, colorPhase + 0.25) * 0.46;
  stars += warpStream(r, lr, angle, t, 131.0, 2.55, 0.76, 1.834, 31.9, pixelSize, colorPhase + 0.30) * 0.38;

  // Ultra-lightweight analytical deep-space nebula & relativistic horizon glow
  float swirl = 0.5 + 0.5 * sin(p.x * 2.1 + p.y * 1.7 - t * 0.18) * cos(p.x * 1.4 - p.y * 2.3 + t * 0.14);
  float bandY = p.y - p.x * 0.13 + 0.05 * sin(p.x * 2.4 + t * 0.20);
  float dustBand = exp(-pow(bandY / 0.28, 2.0)) * (0.55 + 0.45 * swirl) * smoothstep(1.5, 0.15, r);

  vec2 lp = p * vec2(0.76, 1.15);
  float lensR = length(lp);
  float lensHalo = exp(-pow((lensR - 0.58) / 0.20, 2.0)) * (0.55 + 0.45 * swirl);
  float photonArc = exp(-pow((lensR - 0.57) / 0.014, 2.0)) * (0.45 + 0.55 * sin(angle - t * 0.22));

  // Harmonious evolving tri-tone nebula colors
  vec3 tonePrimary   = cosmicPalette(colorPhase);
  vec3 toneSecondary = cosmicPalette(colorPhase + 0.22);
  vec3 toneTertiary  = cosmicPalette(colorPhase + 0.44);

  // Generous calm readability sanctuary covering headline, chips & central content
  float headDist = length((uv - vec2(0.5, 0.68)) * vec2(aspect * 0.72, 1.35));
  float sanctuary = smoothstep(0.22, 0.72, headDist);
  float calmMask = 0.10 + 0.90 * sanctuary;

  // --- Night Mode (#090b10 Deep Space — restrained, living color drift) ---
  vec3 nightBg = vec3(0.0353, 0.0431, 0.0627);
  vec3 nightNebula =
    tonePrimary   * (dustBand * 0.24 + lensHalo * 0.14) +
    toneSecondary * (dustBand * swirl * 0.12 + photonArc * 0.09) +
    toneTertiary  * lensHalo * smoothstep(-0.5, 0.7, p.x) * 0.11;

  vec3 darkLight = nightNebula * calmMask + stars * (0.14 + 0.44 * sanctuary);
  darkLight = darkLight / (1.0 + darkLight * 0.85);
  vec3 nightCol = nightBg + darkLight * 0.78;

  // --- Day Mode (#f8fafc — airy pastel celestial drift) ---
  vec3 dayBg = vec3(0.9725, 0.9804, 0.9882);
  float dayMist = clamp((dustBand * 0.18 + lensHalo * 0.12) * calmMask, 0.0, 0.34);
  vec3 dayMistTone = mix(
    mix(vec3(1.0), tonePrimary, 0.28),
    mix(vec3(1.0), toneSecondary, 0.30),
    smoothstep(-0.6, 0.6, p.x)
  );
  vec3 dayCol = mix(dayBg, dayMistTone, dayMist);

  float starLum = clamp(dot(stars, vec3(0.30, 0.45, 0.25)) * (0.12 + 0.52 * sanctuary), 0.0, 1.1);
  float starCurve = starLum / (1.0 + starLum * 0.95);
  vec3 dayNeedleCol = mix(tonePrimary, toneSecondary, swirl) * 0.88;
  dayCol = mix(dayCol, dayNeedleCol, starCurve * 0.30);
  dayCol = mix(dayCol, tonePrimary, clamp(photonArc * 0.045 * calmMask, 0.0, 0.075));

  vec3 col = mix(dayCol, nightCol, u_theme);
  vec3 pageBg = mix(dayBg, nightBg, u_theme);

  // Seamless fade into exact page background at bottom seam & top navbar
  float bottomFade = smoothstep(0.0, 0.24, uv.y);
  float topFade = smoothstep(1.0, 0.85, uv.y);
  col = mix(pageBg, col, bottomFade * topFade);

  gl_FragColor = vec4(col, 1.0);
}
`;

class InterstellarWarpShader {
  constructor(canvas, options = {}) {
    this.canvas = canvas;
    this.gl = null;
    this.program = null;
    this.uniforms = {};
    this.rafId = 0;
    this.visible = true;
    this.startTime = performance.now();
    this.mouse = { x: 0.5, y: 0.62, tx: 0.5, ty: 0.62 };
    this.themeVal = options.initialTheme ?? 0;
    this.themeTarget = this.themeVal;
    this.scrollVal = 0;
    this.scrollTarget = 0;
    this.reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    this.boundRender = this.render.bind(this);
    this.init();
  }

  init() {
    if (!this.canvas) return;
    const gl = this.canvas.getContext('webgl', {
      alpha: false,
      antialias: false,
      depth: false,
      stencil: false,
      powerPreference: 'high-performance',
      preserveDrawingBuffer: true,
    });
    if (!gl) {
      this.canvas.classList.add('shader-fallback');
      return;
    }
    this.gl = gl;

    const vs = this.compile(gl.VERTEX_SHADER, VERT_SRC);
    const fs = this.compile(gl.FRAGMENT_SHADER, INTERSTELLAR_FAST_FRAG_SRC);
    if (!vs || !fs) {
      this.canvas.classList.add('shader-fallback');
      return;
    }

    const program = gl.createProgram();
    gl.attachShader(program, vs);
    gl.attachShader(program, fs);
    gl.linkProgram(program);
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
      this.canvas.classList.add('shader-fallback');
      return;
    }
    this.program = program;
    gl.useProgram(program);

    const buf = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, buf);
    gl.bufferData(
      gl.ARRAY_BUFFER,
      new Float32Array([-1, -1, 1, -1, -1, 1, -1, 1, 1, -1, 1, 1]),
      gl.STATIC_DRAW
    );

    const posLoc = gl.getAttribLocation(program, 'a_pos');
    gl.enableVertexAttribArray(posLoc);
    gl.vertexAttribPointer(posLoc, 2, gl.FLOAT, false, 0, 0);

    this.uniforms = {
      res: gl.getUniformLocation(program, 'u_res'),
      time: gl.getUniformLocation(program, 'u_time'),
      mouse: gl.getUniformLocation(program, 'u_mouse'),
      theme: gl.getUniformLocation(program, 'u_theme'),
      scroll: gl.getUniformLocation(program, 'u_scroll'),
    };

    this.resize();
    this.bindEvents();
    this.canvas.dataset.shaderReady = 'true';

    if (this.reducedMotion) {
      this.drawFrame(2.4);
    } else {
      this.rafId = requestAnimationFrame(this.boundRender);
    }
  }

  compile(type, source) {
    const { gl } = this;
    const shader = gl.createShader(type);
    gl.shaderSource(shader, source);
    gl.compileShader(shader);
    if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
      gl.deleteShader(shader);
      return null;
    }
    return shader;
  }

  resize() {
    if (!this.gl || !this.canvas) return;
    const rect = this.canvas.getBoundingClientRect();
    const scale = Math.min(window.devicePixelRatio || 1, 1.5);
    const w = Math.max(2, Math.floor(rect.width * scale));
    const h = Math.max(2, Math.floor(rect.height * scale));
    if (this.canvas.width !== w || this.canvas.height !== h) {
      this.canvas.width = w;
      this.canvas.height = h;
      this.gl.viewport(0, 0, w, h);
      const now = performance.now();
      this.drawFrame(this.reducedMotion ? 2.4 : (now - this.startTime) * 0.001);
    }
  }

  bindEvents() {
    this.resizeObserver = new ResizeObserver(() => this.resize());
    this.resizeObserver.observe(this.canvas);

    this.intersectionObserver = new IntersectionObserver(
      (entries) => {
        const entry = entries[0];
        this.visible = Boolean(entry && entry.isIntersecting);
        if (this.visible && !this.reducedMotion && !this.rafId) {
          this.rafId = requestAnimationFrame(this.boundRender);
        }
      },
      { threshold: 0.01 }
    );
    this.intersectionObserver.observe(this.canvas);

    document.addEventListener('visibilitychange', () => {
      if (!document.hidden && this.visible && !this.reducedMotion && !this.rafId) {
        this.rafId = requestAnimationFrame(this.boundRender);
      }
    });

    window.addEventListener(
      'pointermove',
      (e) => {
        if (!this.visible) return;
        const rect = this.canvas.getBoundingClientRect();
        if (rect.width <= 0 || rect.height <= 0) return;
        this.mouse.tx = Math.min(1.15, Math.max(-0.15, (e.clientX - rect.left) / rect.width));
        this.mouse.ty = Math.min(1.15, Math.max(-0.15, 1.0 - (e.clientY - rect.top) / rect.height));
      },
      { passive: true }
    );

    window.addEventListener(
      'scroll',
      () => {
        if (!this.visible) return;
        this.scrollTarget = Math.min(2.0, (window.scrollY || 0) / Math.max(window.innerHeight, 1));
      },
      { passive: true }
    );
  }

  setTheme(isNight) {
    this.themeTarget = isNight ? 1.0 : 0.0;
    if (this.reducedMotion) {
      this.themeVal = this.themeTarget;
      this.drawFrame(2.4);
    }
  }

  drawFrame(elapsedSeconds) {
    const { gl, program, uniforms } = this;
    if (!gl || !program) return;

    this.mouse.x += (this.mouse.tx - this.mouse.x) * 0.06;
    this.mouse.y += (this.mouse.ty - this.mouse.y) * 0.06;
    this.themeVal += (this.themeTarget - this.themeVal) * 0.1;
    this.scrollVal += (this.scrollTarget - this.scrollVal) * 0.1;

    gl.useProgram(program);
    if (uniforms.res) gl.uniform2f(uniforms.res, this.canvas.width, this.canvas.height);
    if (uniforms.time) gl.uniform1f(uniforms.time, elapsedSeconds);
    if (uniforms.mouse) gl.uniform2f(uniforms.mouse, this.mouse.x, this.mouse.y);
    if (uniforms.theme) gl.uniform1f(uniforms.theme, this.themeVal);
    if (uniforms.scroll) gl.uniform1f(uniforms.scroll, this.scrollVal);

    gl.drawArrays(gl.TRIANGLES, 0, 6);
  }

  render(now) {
    if (!this.visible || document.hidden) {
      this.rafId = 0;
      return;
    }
    this.drawFrame((now - this.startTime) * 0.001);
    this.rafId = requestAnimationFrame(this.boundRender);
  }
}

export function initAboutShaders(isNightInitial) {
  const heroCanvas = document.getElementById('abp-hero-shader');
  const surface = heroCanvas
    ? new InterstellarWarpShader(heroCanvas, {
        initialTheme: isNightInitial ? 1.0 : 0.0,
      })
    : null;

  return {
    setTheme(isNight) {
      if (surface) surface.setTheme(isNight);
    },
  };
}
