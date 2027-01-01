//go:build integration

package headless

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// paced is a page that draws with WebGL on every frame, each frame costly in
// software, and answers verdict once it has drawn 12 of them. Of the time that
// took, waited is what it spent at the start of its frames until the one before
// was drawn. A fence does not say that in time: the browser reports it in a task
// of its own, which on a busy machine comes after the next frame.
func paced(kind, verdict string) Page {
	return Page{
		Document: []byte(`<!DOCTYPE html><html><body style="margin:0"><canvas id="c" width="1200" height="800"></canvas><script>
var gl=document.getElementById("c").getContext("` + kind + `"),frames=0,waited=0,pixel=new Uint8Array(4),began=performance.now();
function shader(type,source){var s=gl.createShader(type);gl.shaderSource(s,source);gl.compileShader(s);return s;}
var p=gl.createProgram();
gl.attachShader(p,shader(gl.VERTEX_SHADER,"attribute vec2 a;void main(){gl_Position=vec4(a,0,1);}"));
gl.attachShader(p,shader(gl.FRAGMENT_SHADER,"precision highp float;uniform float t;void main(){float a=0.;for(int i=0;i<400;i++)a+=sin(gl_FragCoord.x*.01*float(i)+t);gl_FragColor=vec4(fract(a),.4,.6,1);}"));
gl.linkProgram(p);gl.useProgram(p);
gl.bindBuffer(gl.ARRAY_BUFFER,gl.createBuffer());gl.bufferData(gl.ARRAY_BUFFER,new Float32Array([-1,-1,3,-1,-1,3]),gl.STATIC_DRAW);
gl.enableVertexAttribArray(0);gl.bindAttribLocation(p,0,"a");gl.vertexAttribPointer(0,2,gl.FLOAT,false,0,0);
var done=new Promise(function(resolve){requestAnimationFrame(function draw(){
  var asked=performance.now();gl.readPixels(0,0,1,1,gl.RGBA,gl.UNSIGNED_BYTE,pixel);waited+=performance.now()-asked;
  if(frames===12)return resolve();
  gl.uniform1f(gl.getUniformLocation(p,"t"),frames++);gl.drawArrays(gl.TRIANGLES,0,3);gl.flush();
  requestAnimationFrame(draw);
});});
</script></body></html>`),
		Width: 1200, Height: 800, Scale: 1, Ready: `done.then(function(){` + verdict + `})`,
	}
}

// TestRendererIntegration_FramesAreNotQueued_RealDB holds #3751: a page that
// draws with WebGL asks for a frame only once the one before it is drawn, so
// its picture does not wait behind frames nobody will see, and what the page
// had bound is as it left it.
func TestRendererIntegration_FramesAreNotQueued_RealDB(t *testing.T) {
	r := New(startRenderer(t, nil, nil), nil)
	render := func(t *testing.T, p Page) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		_, err := r.Render(ctx, p)
		require.NoError(t, err)
	}
	t.Run("each is drawn before the next is asked for", func(t *testing.T) {
		render(t, paced("webgl2", `var all=performance.now()-began;return waited>all/2?"frames were asked for before the last was drawn: "+Math.round(waited)+" of "+Math.round(all)+" ms were spent waiting for it":"";`))
	})
	t.Run("the older kind", func(t *testing.T) {
		render(t, paced("webgl", `return gl.getError()?"an error was left behind":"";`))
	})
	t.Run("the page's bindings stay", func(t *testing.T) {
		render(t, paced("webgl2", `
var target=gl.createFramebuffer(),pack=gl.createBuffer();
return new Promise(function(resolve){requestAnimationFrame(function(){
  gl.bindFramebuffer(gl.FRAMEBUFFER,target);gl.bindBuffer(gl.PIXEL_PACK_BUFFER,pack);
  requestAnimationFrame(function(){
    if(gl.getParameter(gl.READ_FRAMEBUFFER_BINDING)!==target)return resolve("the framebuffer was changed");
    if(gl.getParameter(gl.PIXEL_PACK_BUFFER_BINDING)!==pack)return resolve("the pack buffer was changed");
    resolve(gl.getError()?"an error was left behind":"");
  });
});});`))
	})
	t.Run("a frame that throws", func(t *testing.T) {
		render(t, paced("webgl2", `
return new Promise(function(resolve){var said="";window.addEventListener("error",function(e){said=e.message;e.preventDefault();});
  requestAnimationFrame(function(){requestAnimationFrame(function(){resolve(/broken/.test(said)?"":"the page's own error was lost");});throw new Error("broken");});});`))
	})
}
