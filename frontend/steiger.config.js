import { existsSync, readdirSync } from "node:fs";
import { join, parse } from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig } from "steiger";
import { createFsdPlugin } from "@feature-sliced/steiger-plugin";

function fail(message) {
  process.stderr.write(`[steiger] ${message}\n`);
  process.exit(1);
}

const srcRoot = fileURLToPath(new URL("./src", import.meta.url));
const slicedLayers = ["entities", "features", "widgets", "pages"];
const sliceMarkers = new Set();

// ADR-0032 slices are shallow and have no mandatory segments. Steiger only
// recognizes a slice when a child matches a segment name, so derive markers
// from each slice's current children instead of maintaining a manual list.
for (const layer of slicedLayers) {
  const layerDir = join(srcRoot, layer);
  if (!existsSync(layerDir)) {
    continue;
  }
  for (const entry of readdirSync(layerDir, { withFileTypes: true })) {
    if (!entry.isDirectory()) {
      continue;
    }
    const sliceDir = join(layerDir, entry.name);
    if (!existsSync(join(sliceDir, "index.ts"))) {
      fail(`${layer}/${entry.name} must have index.ts as its public API`);
    }
    const markers = readdirSync(sliceDir, { withFileTypes: true })
      .map((child) => parse(child.name).name)
      .filter((name) => name !== "index");
    if (markers.length === 0) {
      fail(`${layer}/${entry.name} needs a non-index child for slice detection`);
    }
    for (const marker of markers) {
      sliceMarkers.add(marker);
    }
  }
}

const fsd = createFsdPlugin({ additionalSegments: [...sliceMarkers] });

export default defineConfig([
  fsd.plugin,
  {
    files: ["./src/**"],
    rules: {
      "fsd/forbidden-imports": "error",
    },
  },
  {
    files: ["./src/**"],
    ignores: ["./src/shared/**"],
    rules: {
      "fsd/no-public-api-sidestep": "error",
    },
  },
]);
