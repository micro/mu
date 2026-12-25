// The repository owns source. The server receives one sandboxed HTML artifact.
import {readFileSync,writeFileSync} from "node:fs";
import {fileURLToPath} from "node:url";
process.chdir(fileURLToPath(new URL(".",import.meta.url)));
const read = path => readFileSync(path,"utf8");
const source=read("index.html"), css=read("style.css"), js=read("main.js");
function inject(html,tag,body) {
  if(!body.trim())return html;
  const close=tag==="style"?"head":"body";
  const i=html.toLowerCase().lastIndexOf("</"+close+">");
  if(i<0 || body.toLowerCase().includes("</"+tag))throw Error("Check "+tag+" content and closing "+close+" tag");
  return html.slice(0,i)+"<"+tag+">\n"+body+"\n</"+tag+">"+html.slice(i);
}
const html=inject(inject(source,"style",css),"script",js);
if(!html.trim() || Buffer.byteLength(html)>262144)throw Error("Expected a nonempty app up to 256 KiB");
writeFileSync("dist.html",html);
if(process.argv.includes("--deploy")){
  const {MU_URL,MU_TOKEN,MU_APP}=process.env;
  if(!MU_TOKEN || !MU_APP || !MU_URL)throw Error("Set MU_URL, MU_APP and MU_TOKEN outside Git");
  const url=new URL(MU_URL);
  if(url.origin!==MU_URL || (url.protocol!=="https:" && !(url.protocol==="http:" && ["localhost","127.0.0.1"].includes(url.hostname))))throw Error("Use an HTTPS origin or local development server");
  const res=await fetch(url.origin+"/api/v1/apps/edit",{method:"POST",redirect:"error",headers:{"Authorization":"Bearer "+MU_TOKEN,"Content-Type":"application/json"},body:JSON.stringify({slug:MU_APP,html})});
  if(!res.ok)throw Error("Micro rejected update ("+res.status+")");
  const data=await res.json();
  if(data.error || !data.result)throw Error("No update confirmation");
  console.log(data.result);
}
