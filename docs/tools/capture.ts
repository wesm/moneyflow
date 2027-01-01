import { mkdir } from "node:fs/promises";
import { resolve, join } from "node:path";
import { chromium } from "../../web/node_modules/playwright";
import { startE2EServer } from "../../web/scripts/e2e-server";
import prepareE2EBinaries from "../../web/scripts/e2e-binaries";

// Build tooling only: the application uses its real --demo startup path.
// No profile path, credentials, provider connection, or fixture override is accepted.
const output = resolve(import.meta.dir, "../.screenshots");
await mkdir(output, { recursive: true });

const cleanupBinaries = await prepareE2EBinaries();
try {
  const server = await startE2EServer();
  try {
    const browser = await chromium.launch();
    try {
      const page = await browser.newPage({
        viewport: { width: 1440, height: 900 },
        deviceScaleFactor: 2,
        colorScheme: "dark",
      });
      await page.goto(server.url);
      await page.getByRole("grid", { name: "Financial results" }).waitFor();
      await page.evaluate(() => document.fonts.ready);
      await page.screenshot({ path: join(output, "web-browse.png") });
      console.log("Captured web-browse.png");
    } finally {
      await browser.close();
    }
  } finally {
    await server.stop();
  }
} finally {
  await cleanupBinaries();
}
