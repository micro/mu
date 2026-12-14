package apps

import (
	_ "embed"
	"encoding/json"
)

//go:embed static/theme.css
var themeCSS string

func themeShim() string { return "<script>" + themeScript() + "</script>" }

func themeScript() string {
	css, _ := json.Marshal(themeCSS)
	return `(function(){if(typeof document==='undefined')return;var style=document.createElement('style');style.setAttribute('data-mu-theme-kit','');style.textContent=` + string(css) + `;document.head.append(style);window.mu.ui={theme:function(name){if(name!=='calm'&&name!=='plain')throw new Error('Unknown theme');document.documentElement.setAttribute('data-mu-theme',name)}};window.mu.ui.theme('calm');})();`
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
