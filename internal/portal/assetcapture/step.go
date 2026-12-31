package assetcapture

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
)

// captureStep is added at the head of a document a capture draws, so it runs
// before any script the document carries.
//
// A deck is an HTML document that loads the slide runtime the platform serves
// (#1767), a global its script tag assigns. The step takes that assignment
// through a property setter, as the PDF print step does
// (internal/httpserver/pdfhttp), and before the document initializes the
// runtime turns transitions, controls and the address hash off. Once the deck
// is ready it reports how many slides it has (a request to slidesPath the
// capture answers) and moves to slide SLIDE at its last build step. A
// document that never assigns the runtime is a page, drawn once it has
// loaded and its fonts are in. The maps on either are the renderer's to wait
// for (headless.Page.Maps, #3729).
//
// Either way the step resolves window.__captureReady, which Ready waits on.
const captureStep = `<script>(function(){
var done;
window.__captureReady=new Promise(function(resolve){done=resolve;});
var target=SLIDE;
var runtime;
var hooked=false;
function painted(){requestAnimationFrame(function(){requestAnimationFrame(function(){done("");});});}
Object.defineProperty(window,"Reveal",{
  configurable:true,
  enumerable:true,
  get:function(){return runtime;},
  set:function(value){
    runtime=value;
    if(!hooked&&value&&typeof value.configure==="function"&&typeof value.on==="function"){
      hooked=true;
      value.configure({transition:"none",backgroundTransition:"none",controls:false,progress:false,hash:false,history:false});
      value.on("ready",function(){
        var slides=value.getSlides();
        var go=function(){
          var s=slides[Math.min(target,slides.length)-1];
          if(!s){painted();return;}
          var at=value.getIndices(s);
          var steps=s.querySelectorAll(".fragment").length;
          value.slide(at.h,at.v,steps>0?steps-1:undefined);
          painted();
        };
        fetch("/__capture/slides/"+slides.length).then(go,go);
      });
    }
  }
});
window.addEventListener("load",function(){
  if(hooked)return;
  var fonts=document.fonts&&document.fonts.ready?document.fonts.ready:Promise.resolve();
  fonts.then(painted,painted);
});
})();</script>`

// Ready is the expression the renderer waits on: the step's promise, once
// the document has run far enough to create it.
const Ready = `new Promise(function(resolve){
  var waited = 0;
  (function poll(){
    if (window.__captureReady) {
      window.__captureReady.then(function(v){ resolve(v || ""); }, function(e){ resolve(String((e && e.message) || e)); });
      return;
    }
    waited += 50;
    if (waited > 30000) { resolve("the document did not start"); return; }
    setTimeout(poll, 50);
  })();
})`

var (
	headTag = regexp.MustCompile(`(?i)<head(\s[^>]*)?>`)
	htmlTag = regexp.MustCompile(`(?i)<html(\s[^>]*)?>`)
)

// WithCaptureStep is the document with the capture step at its head, moving
// a deck to slide n (counted from 1).
//
// The step goes just inside <head>, or <html> when there is no head tag, so
// the doctype the document opens with is still the first thing the parser
// sees.
func WithCaptureStep(doc []byte, n int) []byte {
	step := []byte(strings.Replace(captureStep, "SLIDE", strconv.Itoa(max(n, 1)), 1))
	loc := headTag.FindIndex(doc)
	if loc == nil {
		loc = htmlTag.FindIndex(doc)
	}
	if loc == nil {
		return append(step, doc...)
	}
	return bytes.Join([][]byte{doc[:loc[1]], step, doc[loc[1]:]}, nil)
}
