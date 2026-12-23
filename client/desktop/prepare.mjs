import { cp, readFile, writeFile, mkdir, rm } from "node:fs/promises";
const base = new URL("./", import.meta.url);
await rm(new URL("web", base), { recursive: true, force: true });
await cp(new URL("../web/static", base), new URL("web", base), {
  recursive: true,
});
// Keep platform chrome out of the hosted web client and its generated assets.
const index = new URL("web/index.html", base);
const shell = await readFile(index, "utf8");
await cp(new URL("desktop.css", base), new URL("web/desktop.css", base));
await cp(new URL("../../internal/app/html/icon-512.png", base), new URL("web/micro.png", base));
await writeFile(index, shell
  .replace("</head>", '<link rel="stylesheet" href="./desktop.css"></head>')
  .replace("<html ", `<html data-platform="${process.platform}" `));
await cp(new URL("../../LICENSE", base), new URL("LICENSE", base));
await mkdir(new URL("resources", base), { recursive: true });
await cp(
  new URL("../../internal/app/html/icon-512.png", base),
  new URL("resources/icon.png", base),
);
const path = new URL("package.json", base),
  pkg = JSON.parse(await readFile(path));
pkg.version = (await readFile(new URL("../../VERSION", base), "utf8"))
  .trim()
  .replace(/^v/, "");
await writeFile(path, JSON.stringify(pkg, null, 2) + "\n");
