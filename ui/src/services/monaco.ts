import type * as Monaco from "monaco-editor";

// The Monaco bundle's URLs, which carry content hashes (scripts/build.js).
declare const __MONACO_URL__: string;
declare const __MONACO_CSS_URL__: string;
declare const __EDITOR_WORKER_URL__: string;

// Global Monaco instance - loaded lazily, shared across components
let monacoInstance: typeof Monaco | null = null;
let monacoLoadPromise: Promise<typeof Monaco> | null = null;

export function loadMonaco(): Promise<typeof Monaco> {
  if (monacoInstance) {
    return Promise.resolve(monacoInstance);
  }
  if (monacoLoadPromise) {
    return monacoLoadPromise;
  }

  monacoLoadPromise = (async () => {
    // Configure Monaco environment for web workers before importing
    const monacoEnv: Monaco.Environment = {
      getWorkerUrl: () => __EDITOR_WORKER_URL__,
    };
    globalThis.MonacoEnvironment = monacoEnv;

    // Load Monaco CSS if not already loaded
    if (!document.querySelector(`link[href="${__MONACO_CSS_URL__}"]`)) {
      const link = document.createElement("link");
      link.rel = "stylesheet";
      link.href = __MONACO_CSS_URL__;
      document.head.appendChild(link);
    }

    const monaco = (await import(__MONACO_URL__)) as typeof Monaco;
    monacoInstance = monaco;
    return monacoInstance;
  })();

  return monacoLoadPromise;
}
