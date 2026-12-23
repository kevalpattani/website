(()=>{
const d=document,$=(s,r=d)=>r.querySelector(s),$$=(s,r=d)=>[...r.querySelectorAll(s)];
d.documentElement.classList.add("js-enabled");

/* Copy code button */
const copy=t=>{
if(navigator.clipboard?.writeText)return navigator.clipboard.writeText(t);
const a=d.createElement("textarea");a.value=t;a.style.cssText="position:fixed;opacity:0";
d.body.append(a);a.select();try{d.execCommand("copy");}finally{a.remove();}
return Promise.resolve();
};
d.addEventListener("click",e=>{
const b=e.target.closest(".code-copy"),w=b?.closest(".code-block");
const c=w&&($(".lntd:last-child code",w)||$("pre code",w)||$("pre",w));
if(!c)return;
const l=b.dataset.label||=b.textContent.trim()||"Copy";
copy(c.textContent).then(()=>{
b.textContent="Copied";b.classList.add("is-copied");clearTimeout(b._t);
b._t=setTimeout(()=>{b.textContent=l;b.classList.remove("is-copied");},1800);
});
});

/* Expandable zoomable diagram viewer */
const figs=$$("a.figure-zoom");
if(figs.length&&typeof HTMLDialogElement==="function"){
let dlg,img,cap,pct,openLink,scale=1,lastTrigger=null;
const setScale=s=>{
scale=Math.max(0.5,Math.min(4,Math.round(s*100)/100));
img.style.width=Math.round(scale*100)+"%";
img.classList.toggle("is-zoomed",scale>1);
pct.textContent=Math.round(scale*100)+"%";
};
const ensureDlg=()=>{
if(dlg)return;
dlg=d.createElement("dialog");
dlg.className="diagram-modal";
dlg.setAttribute("aria-label","Full-resolution diagram viewer");
dlg.innerHTML=`<div class="diagram-modal-bar"><p class="diagram-modal-caption"></p><div class="diagram-modal-controls"><button type="button" class="diagram-modal-btn" data-act="out" aria-label="Zoom out">&minus;</button><button type="button" class="diagram-modal-btn" data-act="reset" aria-label="Reset zoom">100%</button><button type="button" class="diagram-modal-btn" data-act="in" aria-label="Zoom in">+</button><a class="diagram-modal-open" target="_blank" rel="noopener noreferrer" aria-label="Open raw image in new tab">Raw</a><button type="button" class="diagram-modal-btn" data-act="close" aria-label="Close diagram viewer">Close</button></div></div><div class="diagram-modal-stage"><img class="diagram-modal-img" alt=""></div>`;
d.body.append(dlg);
img=$(".diagram-modal-img",dlg);
cap=$(".diagram-modal-caption",dlg);
pct=$('[data-act="reset"]',dlg);
openLink=$(".diagram-modal-open",dlg);
dlg.addEventListener("click",e=>{
if(e.target===dlg){dlg.close();return;}
const act=e.target.closest("[data-act]")?.dataset.act;
if(act==="in")setScale(scale+0.25);
else if(act==="out")setScale(scale-0.25);
else if(act==="reset")setScale(1);
else if(act==="close")dlg.close();
});
img.addEventListener("click",()=>setScale(scale>1?1:2));
$(".diagram-modal-stage",dlg).addEventListener("wheel",e=>{
if(!e.ctrlKey&&!e.metaKey)return;
e.preventDefault();
setScale(scale+(e.deltaY<0?0.25:-0.25));
},{passive:false});
dlg.addEventListener("close",()=>{lastTrigger?.focus();});
};
figs.forEach(a=>a.addEventListener("click",e=>{
if(e.metaKey||e.ctrlKey||e.shiftKey||e.altKey)return;
e.preventDefault();
ensureDlg();
lastTrigger=a;
const srcImg=$("img",a);
img.src=a.href;
img.alt=srcImg?.alt||"";
cap.textContent=a.dataset.caption||srcImg?.alt||"";
openLink.href=a.href;
setScale(1);
dlg.showModal();
}));
}

/* Blog archive search & topic filtering */
const q=$("#archive-search"),tb=$$(".tag-filter-btn");
if(!q&&!tb.length)return;
const it=$$(".article-item"),gr=$$(".archive-year-group"),ctrl=$(".archive-controls");
let st=$("#archive-status")||$(".archive-status"),tag="";
if(!st&&ctrl){st=d.createElement("p");st.className="archive-status";st.setAttribute("aria-live","polite");ctrl.append(st);}
const run=()=>{
const v=(q?.value||"").trim().toLowerCase();let n=0;
it.forEach(i=>{
const s=(i.dataset.search||i.textContent||"").toLowerCase();
const ok=(!v||s.includes(v))&&(!tag||(i.dataset.tags||"").toLowerCase().split(",").map(x=>x.trim()).includes(tag));
i.hidden=!ok;if(ok)n++;
});
gr.forEach(g=>{g.hidden=!$(".article-item:not([hidden])",g);});
if(st)st.textContent=!v&&!tag?"":n?`Showing ${n} of ${it.length} articles.`:"No matching articles.";
};
q?.addEventListener("input",run);
tb.forEach(b=>b.addEventListener("click",()=>{
const t=(b.dataset.tag||"").toLowerCase();tag=t==="all"||t===tag?"":t;
tb.forEach(x=>{
const xt=(x.dataset.tag||"").toLowerCase(),on=(!tag&&(!xt||xt==="all"))||(tag&&xt===tag);
x.setAttribute("aria-pressed",String(on));x.classList.toggle("is-active",on);
});
run();
}));
})();
