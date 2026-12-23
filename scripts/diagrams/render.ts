import { createHash } from "node:crypto";
import { mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { extname, join, resolve } from "node:path";
import { parseArgs } from "node:util";
import { build } from "esbuild";
import { chromium } from "playwright";

const here = import.meta.dirname;
const diagrams = resolve(here, "../../docs/assets/diagrams");
const excalidrawAssets = resolve(here, "node_modules/@excalidraw/excalidraw/dist/prod");

const { values } = parseArgs({ options: { png: { type: "string" } } });

function sourceMarker(source: Buffer): string {
  const blob = createHash("sha1").update(`blob ${source.length}\0`).update(source).digest("hex");
  return `<!-- hatch-diagram-source: ${blob} -->`;
}

const types: Record<string, string> = {
  ".html": "text/html",
  ".js": "text/javascript",
  ".css": "text/css",
  ".woff2": "font/woff2",
  ".ttf": "font/ttf",
};

const bundle = await mkdtemp(join(tmpdir(), "hatch-diagrams-"));
try {
  await build({
    entryPoints: [join(here, "page.ts")],
    bundle: true,
    format: "esm",
    outfile: join(bundle, "page.js"),
    define: { "process.env.NODE_ENV": '"production"', "process.env.IS_PREACT": '"false"' },
    loader: { ".woff2": "empty", ".ttf": "empty" },
    logLevel: "error",
  });
  await writeFile(
    join(bundle, "index.html"),
    '<!doctype html><script>window.EXCALIDRAW_ASSET_PATH = "/";</script><script type="module" src="/page.js"></script>',
  );

  const server = createServer(async (req, res) => {
    const path = new URL(req.url ?? "/", "http://localhost").pathname;
    const name = path === "/" ? "index.html" : path.slice(1);
    const root = name === "index.html" || name.startsWith("page.") ? bundle : excalidrawAssets;
    const file = resolve(root, name);
    if (!file.startsWith(root)) {
      res.writeHead(403).end();
      return;
    }
    try {
      const body = await readFile(file);
      res
        .writeHead(200, { "content-type": types[extname(file)] ?? "application/octet-stream" })
        .end(body);
    } catch {
      res.writeHead(404).end();
    }
  });
  await new Promise<void>((ready) => server.listen(0, "127.0.0.1", ready));
  const { port } = server.address() as AddressInfo;

  const browser = await chromium.launch();
  try {
    const page = await browser.newPage();
    page.on("pageerror", (error) => console.error(error));
    await page.goto(`http://127.0.0.1:${port}/`);
    await page.waitForFunction(() => typeof window.renderDiagram === "function");

    const names = (await readdir(diagrams)).filter((name) => name.endsWith(".excalidraw")).sort();
    for (const name of names) {
      const source = await readFile(join(diagrams, name));
      const scene = JSON.parse(source.toString("utf8"));
      const svg = await page.evaluate((s) => window.renderDiagram(s), scene);
      const marked = svg.replace(/^(<svg[^>]*>)/, `$1${sourceMarker(source)}`);
      const out = join(diagrams, name.replace(/\.excalidraw$/, ".svg"));
      await writeFile(out, `${marked}\n`);
      console.log(`rendered ${out}`);

      if (values.png) {
        const preview = await browser.newPage({
          deviceScaleFactor: 2,
          viewport: { width: 800, height: 600 },
        });
        await preview.setContent(
          `<body style="margin:0"><img src="data:image/svg+xml;base64,${Buffer.from(marked).toString("base64")}"></body>`,
        );
        await preview.waitForFunction(() => document.querySelector("img")?.complete);
        const png = join(resolve(values.png), name.replace(/\.excalidraw$/, ".png"));
        await preview.locator("img").screenshot({ path: png });
        await preview.close();
        console.log(`preview ${png}`);
      }
    }
  } finally {
    await browser.close();
    server.close();
  }
} finally {
  await rm(bundle, { recursive: true, force: true });
}
