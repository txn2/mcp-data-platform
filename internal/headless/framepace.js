(function(){
// A page asks for its next frame as soon as it has handed over the last one,
// and the renderer draws WebGL in software, far more slowly. Reading one pixel
// back waits until the frame is drawn, so that none are queued.
var contexts=[];
var pixel=new Uint8Array(4);
var getContext=HTMLCanvasElement.prototype.getContext;
var nextFrame=window.requestAnimationFrame;
HTMLCanvasElement.prototype.getContext=function(kind){
  var c=getContext.apply(this,arguments);
  if(c&&/^(experimental-)?webgl/.test(kind)&&contexts.indexOf(c)<0)contexts.push(c);
  return c;
};
// The page's own bindings are put back: a frame may end with any of them.
function wait(gl){
  if(gl.isContextLost())return;
  var second=typeof gl.fenceSync==="function";
  var target=second?gl.READ_FRAMEBUFFER:gl.FRAMEBUFFER;
  var frame=gl.getParameter(second?gl.READ_FRAMEBUFFER_BINDING:gl.FRAMEBUFFER_BINDING);
  var buffer=second?gl.getParameter(gl.PIXEL_PACK_BUFFER_BINDING):null;
  if(buffer)gl.bindBuffer(gl.PIXEL_PACK_BUFFER,null);
  if(frame)gl.bindFramebuffer(target,null);
  gl.readPixels(0,0,1,1,gl.RGBA,gl.UNSIGNED_BYTE,pixel);
  if(frame)gl.bindFramebuffer(target,frame);
  if(buffer)gl.bindBuffer(gl.PIXEL_PACK_BUFFER,buffer);
}
window.requestAnimationFrame=function(draw){
  return nextFrame.call(window,function(now){
    try{draw(now);}finally{contexts.forEach(wait);}
  });
};
})();
