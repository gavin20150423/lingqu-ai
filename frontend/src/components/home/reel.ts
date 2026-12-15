import { artwork, works } from './works'

// A strip of cylindrical screens. Each screen spans 60 degrees. The optical
// axis is fixed, and the helical pitch lifts the previous frame to the left.
const vertex = `#version 300 es
uniform vec2 size;
uniform float offset;
out vec2 uv;
out float light;
void main() {
  uv = vec2(float(gl_VertexID / 2) / 48., float(gl_VertexID % 2));
  float angle = (offset + (uv.x - .5) * .973) * 1.04719755;
  float depth = cos(angle);
  float x = sin(angle);
  float y = (.5 - uv.y) - offset * .245;
  float w = 1. + (1. - depth) * .055;
  gl_Position = vec4(vec2(x,y) * size, -.45 * depth, w);
  light = smoothstep(.0, .12, depth) * (.85 + .15 * depth);
}`
const fragment = `#version 300 es
precision highp float;
in vec2 uv;
in float light;
uniform sampler2D art;
uniform float time;
uniform float layer;
out vec4 color;
// A sparse field of independent motes inside each curved screen.
float specks(vec2 coord, float rate) {
  vec2 cell = floor(coord);
  vec2 seed = fract(cell * vec2(.1031,.1030));
  seed += dot(seed, seed.yx + 33.33);
  float phase = fract(seed.x * seed.y);
  float a = phase * 18. + time * rate;
  vec2 center = .5 + .32 * vec2(sin(a*.46),cos(a*.62));
  float d = distance(fract(coord),center);
  return smoothstep(.45,.9,phase) * (.55 + .45*cos(a)) *
    (1. - smoothstep(.01,.05,d) + .37 * (1. - smoothstep(.0,.18,d)));
}
void main() {
  vec3 rgb = texture(art, uv).rgb;
  // The light on the screen edges follows the curve.
  float edge = min(min(uv.x,1.-uv.x),min(uv.y,1.-uv.y));
  vec3 rim = vec3(.28,.43,.51) * (1. - smoothstep(0.,.002,edge));
  vec3 gleam = vec3(0.);
  vec2 field = uv * vec2(18.,10.);
  if (layer == 0.) {
    gleam += specks(field + vec2(.4,.33)*time,2.5) * vec3(.63,.88,1.) * (1.-uv.y);
  } else if (layer == 1.) {
    float sparks = specks(vec2(field.x * .54,field.y*1.65) + vec2(7.,1.6)*time,5.);
    gleam += (sparks * smoothstep(.5,.8,uv.y) + .12 * (1.+sin(time*2.4)) *
      smoothstep(.63,.92, rgb.r) * (1.-uv.y)) * vec3(1.,.55,.16);
  } else if (layer == 2.) {
    gleam += vec3(1.,.76,.23) * specks(field - vec2(.52,.88)*time,2.8);
  } else if (layer == 3.) {
    gleam += vec3(.88,.77,1.) * specks(field + vec2(.12,.21)*time,3.) * smoothstep(.22,.5,abs(uv.x-.5));
  } else if (layer == 4.) {
    gleam += vec3(.56,.67,.72) * specks(field - vec2(.18,.44)*time,1.7);
    float beam = exp(-abs(uv.x-.5)*130.) * (.55 + .45*sin(time*2.-uv.y*5.));
    gleam += vec3(.56,.036,.008) * beam;
  }
  if (layer == 0. || layer == 3.) {
    float wave = pow(.5 + .5 * cos(uv.x * 13. + uv.y * 5. - time*1.3), 5.);
    gleam += wave * smoothstep(.42,.93,rgb.b) * vec3(.1,.17,.2);
  }
  color = vec4((rgb + gleam + rim) * light,smoothstep(.0,.74,light));
}`

function program(gl: WebGL2RenderingContext) {
  const result = gl.createProgram()
  if (!result) return
  for (const [type, source] of [[gl.VERTEX_SHADER, vertex], [gl.FRAGMENT_SHADER, fragment]] as const) {
    const shader = gl.createShader(type)
    if (!shader) {
      gl.deleteProgram(result)
      return
    }
    gl.shaderSource(shader, source)
    gl.compileShader(shader)
    gl.attachShader(result, shader)
    gl.deleteShader(shader)
  }
  gl.linkProgram(result)
  if (gl.getProgramParameter(result, gl.LINK_STATUS)) return result
  gl.deleteProgram(result)
}

export function createReel(canvas: HTMLCanvasElement, refresh: () => void) {
  const gl = canvas.getContext('webgl2', { alpha: true, antialias: true, depth: false })
  if (!gl) return
  const shader = program(gl)
  if (!shader) return
  // Hide the far side as a screen moves beyond the cylinder’s visible edge.
  gl.enable(gl.CULL_FACE)
  gl.useProgram(shader)
  const size = gl.getUniformLocation(shader, 'size')
  const offset = gl.getUniformLocation(shader, 'offset')
  const time = gl.getUniformLocation(shader, 'time')
  const layer = gl.getUniformLocation(shader, 'layer')
  const textures = new Map<number, WebGLTexture>()
  const images = works.map((_, i) => {
    const img = new Image()
    img.onload = () => {
      const texture = gl.createTexture()
      if (!texture) return
      gl.bindTexture(gl.TEXTURE_2D, texture)
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, img)
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
      gl.generateMipmap(gl.TEXTURE_2D)
      textures.set(i, texture)
      refresh()
    }
    img.src = artwork(i)
    return img
  })
  return {
    resize(width: number, height: number, card: number) {
      const dpr = Math.min(devicePixelRatio, 2, 2400 / width)
      canvas.width = Math.round(width * dpr)
      canvas.height = Math.round(height * dpr)
      gl.viewport(0, 0, canvas.width, canvas.height)
      gl.uniform2f(size, 2 * card / width, 2 * card * 9 / 16 / height)
    },
    render(cursor: number, seconds: number) {
      gl.clear(gl.COLOR_BUFFER_BIT)
      gl.uniform1f(time, seconds)
      for (let i = 0; i < works.length; i++) {
        const texture = textures.get(i)
        if (!texture || Math.abs(i - cursor) >= 2) continue
        gl.bindTexture(gl.TEXTURE_2D, texture)
        gl.uniform1f(layer, i)
        gl.uniform1f(offset, i - cursor)
        gl.drawArrays(gl.TRIANGLE_STRIP, 0, 98)
      }
      return textures.has(Math.round(cursor)) && !gl.isContextLost()
    },
    dispose() {
      images.forEach(img => { img.onload = null })
      textures.forEach(texture => gl.deleteTexture(texture))
      gl.deleteProgram(shader)
    },
  }
}
