package apps

import (
	_ "embed"
	"encoding/json"
)

//go:embed static/theme.css
var themeCSS string

// Only managed catalogue apps inherit Micro's presentation. Other apps
// can opt into the theme without giving up the SDK or changing their URL.
func themeShim(a *App) string {
	script := themeScript()
	if !isManagedXYZ(a) {
		return "<script>" + script + "</script>"
	}
	script += `if (!document.documentElement.hasAttribute('data-mu-theme')) window.mu.ui.theme('calm');`
	return "<script>" + script + "</script>" + framedTitleShim(a.Name)
}

func themeScript() string {
	css, _ := json.Marshal(themeCSS)
	return `(function(){
 if(typeof document==='undefined')return;
 const focus=document.createElement('style');
 focus.textContent=':where(button,a,summary):focus-visible{outline:2px solid #64748b;outline-offset:1px}';
 (document.head||document.documentElement).append(focus);
 const root=document.documentElement;
 const style=document.createElement('style');
 style.setAttribute('data-mu-theme-kit','');
 function theme(name){
  if(name!=='calm'&&name!=='plain')throw new Error('Unknown theme');
  root.setAttribute('data-mu-theme',name);
  if(name==='plain'){style.remove();return;}
  if(!style.isConnected){
   style.textContent=` + string(css) + `;
   document.head.append(style);
  }
 }
 window.mu.ui={theme};
 if(root.getAttribute('data-mu-theme')==='calm')theme('calm');
})();`
}

// framedTitleShim leaves standalone documents and task headings intact.
// Older catalogue apps include their own title and sometimes a category label.
func framedTitleShim(name string) string {
	title, _ := json.Marshal(name)
	return `<script>
(function(){
 if(window.self===window.top)return;
 document.addEventListener('DOMContentLoaded',function(){
  const heading=document.querySelector('h1');
  if(!heading||heading.querySelector('a,button,input,select,textarea,[tabindex],[role],img,svg,canvas'))return;
  const normal=s=>s.trim().replace(/\s+/g,' ').toLowerCase();
  const label=normal(heading.textContent);
  if(!label||label!==normal(` + string(title) + `) && label!==normal(document.title))return;
  heading.style.setProperty('display','none','important');
  const category=heading.previousElementSibling;
  if(category?.matches('.eyebrow')&&!category.childElementCount)category.hidden=true;
 },{once:true});
})();
</script>`
}
