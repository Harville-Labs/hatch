import { exportToSvg } from "@excalidraw/excalidraw";

type Scene = Parameters<typeof exportToSvg>[0];

declare global {
  interface Window {
    renderDiagram: (scene: Scene) => Promise<string>;
  }
}

window.renderDiagram = async (scene) => {
  const svg = await exportToSvg({
    elements: scene.elements,
    appState: {
      ...scene.appState,
      exportBackground: true,
      exportWithDarkMode: false,
      exportScale: 1,
    },
    files: scene.files ?? null,
    exportPadding: 24,
  });
  return new XMLSerializer().serializeToString(svg);
};
