package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/google/uuid"
)

// CheckPreview never receives an account, cookies, bridge or service data. The
// opaque iframe can report only fixed symptoms, never text to feed a model.
func CheckPreview(ctx context.Context, source string) ([]string, error) {
	page, cancel, err := tab(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	return preview(page, source)
}

// Calculation exercises a visible input contract. No executable test code or
// arbitrary selectors are accepted from a generated app.
type Calculation struct {
	Inputs   []string
	Expected string
}

func CheckCalculator(ctx context.Context, source string, cases []Calculation) ([]string, error) {
	if len(cases) == 0 {
		return nil, fmt.Errorf("no acceptance cases")
	}
	page, cancel, err := tab(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	return preview(page, source, cases...)
}

func preview(ctx context.Context, source string, cases ...Calculation) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	examples, _ := json.Marshal(cases)
	nonce := uuid.NewString()
	probe := `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; media-src data: blob:; font-src data:; base-uri 'none'; form-action 'none'">
<script>
(()=>{
document.currentScript.remove();
const nonce="` + nonce + `";
let crashed=false;
const storage=new Map();
Object.defineProperty(window,'localStorage',{value:{getItem:k=>storage.get(String(k))??null,setItem:(k,v)=>storage.set(String(k),String(v)),removeItem:k=>storage.delete(String(k)),clear:()=>storage.clear(),get length(){return storage.size},key:i=>[...storage.keys()][i]??null}});
addEventListener("error",e=>{if(e instanceof ErrorEvent)crashed=true});
addEventListener("unhandledrejection",()=>crashed=true);
addEventListener("load",()=>setTimeout(()=>{
 const examples=` + string(examples) + `;
 let passed=true;
 if(examples){
   try{
     const visible=e=>e && e.getBoundingClientRect().width>0 && e.getBoundingClientRect().height>0;
     for(const example of examples){
       const fields=[...document.querySelectorAll('input')], button=document.querySelector('#calculate');
       if(fields.length!==example.Inputs.length || !visible(button) || button.disabled){passed=false;break}
       for(const [i,field] of fields.entries()){
         if(!visible(field)||field.disabled||field.readOnly)passed=false;
         field.value=example.Inputs[i];
         field.dispatchEvent(new Event('input',{bubbles:true}));
       }
       button.click();
       const answer=document.querySelector('#result');
       if(!visible(answer)||answer.innerText.trim()!==example.Expected)passed=false;
     }
   }catch{passed=false}
 }
 const root=document.documentElement;
 const visible=[...document.querySelectorAll("canvas,svg,img,button,input,[role=button]")].some(e=>e.offsetWidth||e.getBoundingClientRect().width);
 parent.postMessage({nonce,passed,crashed,blank:!visible&&!document.body.innerText.trim(),overflow:root.scrollWidth>innerWidth+2},"*")
},350));
})();
</script>`
	doc, _ := json.Marshal("<!doctype html>" + probe + source)
	if err := chromedp.Run(ctx, network.Enable(), network.SetBlockedURLs().WithURLPatterns([]*network.BlockPattern{{URLPattern: "*://*:*/*", Block: true}})); err != nil {
		return nil, err
	}
	var issues []string
	for _, size := range [][2]int{{360, 740}, {1280, 800}} {
		var result struct{ Passed, Crashed, Blank, Overflow bool }
		script := fmt.Sprintf(`(()=>{
 document.body.replaceChildren();
 const frame=document.createElement("iframe");
 frame.sandbox="allow-scripts";frame.width=%d;frame.height=%d;
 window.check=null;
 window.onmessage=e=>{if(window.check===null&&e.data?.nonce===%q&&e.source===frame.contentWindow&&e.data&&typeof e.data.blank==="boolean"){
 window.check={passed:e.data.passed===true,crashed:!!e.data.crashed,blank:e.data.blank,overflow:!!e.data.overflow};
 }};
 frame.srcdoc=%s;document.body.append(frame);
 })()`, size[0], size[1], nonce, doc)
		if err := chromedp.Run(ctx, chromedp.Navigate("about:blank"), chromedp.Evaluate(script, nil), chromedp.Poll("window.check", &result, chromedp.WithPollingTimeout(4*time.Second))); err != nil {
			return nil, err
		}
		if len(cases) > 0 && !result.Passed {
			issues = append(issues, fmt.Sprintf("Calculation failed at %dpx", size[0]))
		}
		if result.Crashed {
			issues = append(issues, fmt.Sprintf("JavaScript failed during startup at %dpx", size[0]))
		}
		if result.Blank {
			issues = append(issues, fmt.Sprintf("No visible content at %dpx", size[0]))
		}
		if result.Overflow {
			issues = append(issues, fmt.Sprintf("Horizontal page overflow at %dpx", size[0]))
		}
	}
	return issues, nil
}
