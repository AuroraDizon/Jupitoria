"use strict";
/* Jupiter's clouds behind the glass, drifting slowly. The picture was made by stirring bands of color with
   winds like Jupiter's (tools/clouds.py); here every bit of cloud is carried a little way along those same
   winds, and before it has gone far it fades into the next round. Drawn by the graphics card, a few times
   a second, and not at all while the window is hidden. */
const Clouds = (() => {
  const c = $("#clouds"), calm = matchMedia("(prefers-reduced-motion: reduce)").matches, FPS = 20, ROUND = 80; // seconds
  const VERT = "#version 300 es\nin vec2 a;out vec2 p;void main(){p=a*.5+.5;gl_Position=vec4(a,0,1);}";
  const FRAG = `#version 300 es
precision highp float;
in vec2 p; out vec4 o;
uniform sampler2D sky, wind; uniform float t, bright; uniform vec2 fit;
vec2 blow(vec2 q){ return (texture(wind, q).rg * 2. - 1.) * vec2(1., 1.6); }
vec3 carried(vec2 q, float far){ // follow the wind back in small steps, so round storms turn instead of smear
  for (int i = 0; i < 5; i++){ vec2 m = q - blow(q) * far * .1; q -= blow(m) * far * .2; }
  return texture(sky, q).rgb;
}
void main(){
  vec2 q = (vec2(p.x, 1. - p.y) - .5) * fit + vec2(.5 + t * .00035, .5 + sin(t * .011) * .012);
  float k = fract(t / ${ROUND}.), l = fract(k + .5), far = .085;
  vec3 a = carried(q, (k - .5) * far), b = carried(q, (l - .5) * far);
  float w = smoothstep(0., 1., abs(1. - 2. * k));
  vec3 x = mix(a, b, w); float g = dot(x, vec3(.3, .59, .11));
  x = mix(vec3(g), x, 1.18) * bright;
  x *= .93 + .07 * sin(t * .05 + p.x * 3. + p.y * 2.);             // light moving over it
  x *= 1. - .55 * smoothstep(.35, .95, length((p - vec2(.45, .55)) * vec2(1.05, 1.15))); // night at the edges
  float hi = max(x.r, max(x.g, x.b));
  x *= mix(.5, 1., smoothstep(.05, .5, hi));                       // the hollows between the clouds sink into the dark
  float dusk = dot(p - .5, normalize(vec2(.8, -.6))) + .03 * sin(t * .02) + (hi - .3) * .22; // the planet's night side; tall clouds catch the last light
  x *= mix(vec3(.86), vec3(.24, .25, .31), smoothstep(-.3, .5, dusk));
  o = vec4(pow(x, vec3(1.12)), 1.);
}`;
  let gl, prog, at, wait = 0, on = false, ready = false, failed = false, spent = Math.random() * 400, last = 0;
  const pic = src => new Promise((a, b) => { const i = new Image(); i.onload = () => a(i); i.onerror = b; i.src = src; });
  async function make(){
    gl = c.getContext("webgl2", {alpha: false, antialias: false, powerPreference: "low-power", preserveDrawingBuffer: false}); if (!gl) throw new Error("no WebGL");
    const [sky, wind] = await Promise.all([pic("/clouds.webp"), pic("/winds.png")]);
    prog = gl.createProgram(); for (const [k, s] of [[gl.VERTEX_SHADER, VERT], [gl.FRAGMENT_SHADER, FRAG]]){ const x = gl.createShader(k); gl.shaderSource(x, s); gl.compileShader(x); if (!gl.getShaderParameter(x, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(x)); gl.attachShader(prog, x); }
    gl.linkProgram(prog); if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) throw new Error("link"); gl.useProgram(prog);
    gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer()); gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW); const a = gl.getAttribLocation(prog, "a"); gl.enableVertexAttribArray(a); gl.vertexAttribPointer(a, 2, gl.FLOAT, false, 0, 0);
    [sky, wind].forEach((im, i) => { gl.activeTexture(gl.TEXTURE0 + i); gl.bindTexture(gl.TEXTURE_2D, gl.createTexture()); gl.pixelStorei(gl.UNPACK_COLORSPACE_CONVERSION_WEBGL, gl.NONE); gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, im); gl.generateMipmap(gl.TEXTURE_2D); gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR); });
    at = n => gl.getUniformLocation(prog, n); gl.uniform1i(at("sky"), 0); gl.uniform1i(at("wind"), 1); at = Object.fromEntries(["t", "bright", "fit"].map(n => [n, at(n)])); ready = true;
  }
  function draw(){
    const now = performance.now(); spent += last ? Math.min(.25, (now - last) / 1000) * set.cloudSpeed : 0; last = now;
    const d = Math.min(1.25, devicePixelRatio || 1), w = Math.round(innerWidth * d), h = Math.round(innerHeight * d); if (c.width !== w || c.height !== h){ c.width = w; c.height = h; gl.viewport(0, 0, w, h); }
    const wide = w / h / 1.6, z = .82; gl.uniform2f(at.fit, wide > 1 ? z : z * wide, wide > 1 ? z / wide : z); gl.uniform1f(at.t, spent); gl.uniform1f(at.bright, .25 + set.cloudLight * .75); gl.drawArrays(gl.TRIANGLES, 0, 3);
  }
  function run(){ clearTimeout(wait); if (!on || !ready || document.hidden) return; requestAnimationFrame(draw); if (!calm && set.cloudSpeed > 0) wait = setTimeout(run, 1000 / FPS); }
  /* gives false when this PC can't show it, and the stars are shown instead */
  function show(yes){
    yes = yes && !failed; c.hidden = !yes; document.documentElement.classList.toggle("clouds", yes); if (yes === on && ready) return run() || yes; on = yes; last = 0;
    if (on && !gl) make().then(run, e => { console.warn("clouds:", e); failed = true; on = false; Sky.reset(); }); else run();
    return on;
  }
  c.addEventListener("webglcontextlost", e => { e.preventDefault(); ready = false; gl = null; clearTimeout(wait); });
  c.addEventListener("webglcontextrestored", () => { if (on) make().then(run, () => {}); });
  addEventListener("resize", () => on && ready && requestAnimationFrame(draw)); document.addEventListener("visibilitychange", () => { last = 0; run(); });
  return {show, at: s => { spent = s; run(); }};
})();
