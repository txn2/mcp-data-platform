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
// runtime turns transitions, controls, the address hash and slides that advance
// by themselves off. Once the deck is ready it reports how many slides it has (a
// request to slidesPath the capture answers) and moves to slide SLIDE at its
// last build step.
//
// A deck may move itself after that, as one does that fills a chart from data
// and then shows its first slide (#3760). The step moves it back each time, before
// the browser draws the other slide, at most MOVES times: a deck that answers
// every move with its own would never end. It reports the slide the deck is on
// (slidePath) before the picture, and again whenever that changes.
//
// The options a document gives the runtime outrank the step's, and a slide can
// name a transition of its own. The renderer holds the clock of every animation
// still (headless.freezeAnimations), so such a change of slide would never end,
// and what the deck does at its end, as making a map, would not be done. The
// step puts each transition at its end, with those that this starts, at most
// ENDS times over, before it is done (#3765).
//
// A document that never assigns the runtime is a page, drawn once it has
// loaded and its fonts are in. The maps on either are the renderer's to wait
// for (headless.Page.Maps, #3729).
//
// Either way the step resolves window.__captureReady, which Ready waits on.
const captureStep = `<script>(function(){
var done;
window.__captureReady=new Promise(function(resolve){done=resolve;});
var target=SLIDE;
var moves=MOVES;
var runtime;
var hooked=false;
function frames(then){requestAnimationFrame(function(){requestAnimationFrame(then);});}
function painted(){frames(function(){done("");});}
var ends=ENDS;
function changed(){
  frames(function(){
    var moving=document.getAnimations().filter(function(a){
      return a.playState!=="finished"&&a.effect&&isFinite(a.effect.getComputedTiming().endTime);
    });
    if(!moving.length||ends--<1){done("");return;}
    moving.forEach(function(a){a.currentTime=a.effect.getComputedTiming().endTime;});
    changed();
  });
}
Object.defineProperty(window,"Reveal",{
  configurable:true,
  enumerable:true,
  get:function(){return runtime;},
  set:function(value){
    runtime=value;
    if(!hooked&&value&&typeof value.configure==="function"&&typeof value.on==="function"){
      hooked=true;
      value.configure({transition:"none",backgroundTransition:"none",controls:false,progress:false,hash:false,history:false,autoSlide:false});
      value.on("ready",function(){
        var asked=function(){var all=value.getSlides();return all[Math.min(target,all.length)-1];};
        var move=function(){
          var s=asked();
          if(!s)return;
          var at=value.getIndices(s);
          var steps=s.querySelectorAll(".fragment").length;
          value.slide(at.h,at.v,steps>0?steps-1:undefined);
        };
        var tell=function(){return fetch("/__capture/slide/"+(value.getSlides().indexOf(value.getCurrentSlide())+1));};
        var hold=function(){
          if(value.getCurrentSlide()===asked())return;
          if(moves>0){moves--;move();}else{tell();}
        };
        var go=function(){
          move();
          value.on("slidechanged",function(){Promise.resolve().then(hold);});
          hold();
          requestAnimationFrame(function(){tell().then(changed,changed);});
        };
        fetch("/__capture/slides/"+value.getSlides().length).then(go,go);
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

const (
	// maxMovesBack is how often a deck that moves itself is moved back.
	maxMovesBack = 20
	// maxEnds is how often the transitions of a deck are put at their end: one
	// that ends can start another.
	maxEnds = 20
)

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
	step := []byte(strings.NewReplacer("SLIDE", strconv.Itoa(max(n, 1)), "MOVES", strconv.Itoa(maxMovesBack), "ENDS", strconv.Itoa(maxEnds)).Replace(captureStep))
	loc := headTag.FindIndex(doc)
	if loc == nil {
		loc = htmlTag.FindIndex(doc)
	}
	if loc == nil {
		return append(step, doc...)
	}
	return bytes.Join([][]byte{doc[:loc[1]], step, doc[loc[1]:]}, nil)
}
