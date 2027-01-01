(function(){
var maps=[];
var runtime;
var tracked;
Object.defineProperty(window,"maplibregl",{
  configurable:true,
  enumerable:true,
  get:function(){return runtime;},
  set:function(value){
    runtime=value;
    if(!value||typeof value.Map!=="function"||value.Map===tracked)return;
    tracked=new Proxy(value.Map,{construct:function(Base,args,target){
      var m=Reflect.construct(Base,args,target===tracked?Base:target);
      maps.push(m);
      m.once("remove",function(){maps=maps.filter(function(o){return o!==m;});});
      return m;
    }});
    value.Map=tracked;
  }
});
// A map says idle after the frame that draws its style, its tiles and its
// labels with nothing left to load, move or fade. The repaint has one that is
// already drawn say so again.
function drawn(m){
  return new Promise(function(resolve){
    m.once("idle",resolve);
    m.once("remove",resolve);
    m.triggerRepaint();
  });
}
function finished(m){return m.loaded()&&m.areTilesLoaded()&&!m.isMoving();}
// The page's maps, with those of each frame of its own origin that is shown.
function pageMaps(){
  var out=maps.slice();
  for(var i=0;i<window.frames.length;i++){
    try{
      var f=window.frames[i];
      if(f.frameElement.getClientRects().length)out=out.concat(f.__pageMaps());
    }catch(e){}
  }
  return out;
}
window.__mapCount=function(){return maps.length;};
window.__mapsDrawn=function(bound){
  if(!maps.length)return Promise.resolve();
  var timeout=new Promise(function(resolve){setTimeout(resolve,bound);});
  return Promise.race([Promise.all(maps.map(drawn)),timeout]);
};
window.__pageMaps=pageMaps;
// A page that has loaded the runtime may make its map later, when a slide opens
// or its data has come.
window.__pageMapsToCome=function(){
  if(runtime)return 1;
  for(var i=0;i<window.frames.length;i++){
    try{
      var f=window.frames[i];
      if(f.frameElement.getClientRects().length&&f.__pageMapsToCome())return 1;
    }catch(e){}
  }
  return 0;
};
window.__pageMapsDrawn=function(){
  var all=pageMaps();
  return Promise.all(all.map(drawn)).then(function(){return all.length;});
};
window.__pageMapsLeft=function(){
  return pageMaps().filter(function(m){return !finished(m);}).length;
};
})();
