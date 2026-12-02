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
