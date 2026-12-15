import { useEffect, useMemo, useRef, useState } from "react";
import { yaml as yamlLang } from "@codemirror/lang-yaml";
import { EditorState } from "@codemirror/state";
import { oneDark } from "@codemirror/theme-one-dark";
import { EditorView, lineNumbers } from "@codemirror/view";
import { dump as dumpYaml } from "js-yaml";
import { Check, Copy, Download } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { useUIStore } from "@/store/uiStore";

interface YamlViewerProps {
  raw: Record<string, unknown>;
  filename: string;
}

/**
 * Serializes a Kubernetes resource object to clean YAML, optionally removing
 * verbose metadata.managedFields without mutating the original object.
 */
export function formatManifestYaml(
  raw: Record<string, unknown>,
  hideManagedFields: boolean,
): string {
  const cloned: Record<string, unknown> = structuredClone(raw);
  if (hideManagedFields && cloned.metadata && typeof cloned.metadata === "object") {
    const meta = { ...(cloned.metadata as Record<string, unknown>) };
    delete meta.managedFields;
    cloned.metadata = meta;
  }
  return dumpYaml(cloned, {
    noRefs: true,
    lineWidth: 120,
    sortKeys: false,
  });
}

export function YamlViewer({ raw, filename }: YamlViewerProps) {
  const { t } = useTranslation();
  const theme = useUIStore((s) => s.theme);
  const [hideManagedFields, setHideManagedFields] = useState(true);
  const [copied, setCopied] = useState(false);
  const editorHostRef = useRef<HTMLDivElement | null>(null);

  const yamlText = useMemo(
    () => formatManifestYaml(raw, hideManagedFields),
    [raw, hideManagedFields],
  );

  useEffect(() => {
    const host = editorHostRef.current;
    if (!host) return;

    const extensions = [
      lineNumbers(),
      yamlLang(),
      EditorState.readOnly.of(true),
      EditorView.editable.of(false),
      EditorView.theme({
        "&": { fontSize: "12px", maxHeight: "540px" },
        ".cm-scroller": { overflow: "auto", fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace" },
      }),
    ];
    if (theme === "dark") {
      extensions.push(oneDark);
    }

    const view = new EditorView({
      state: EditorState.create({ doc: yamlText, extensions }),
      parent: host,
    });

    return () => {
      view.destroy();
    };
  }, [yamlText, theme]);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(yamlText);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      // Ignore clipboard failures in restricted environments.
    }
  };

  const handleDownload = () => {
    const blob = new Blob([yamlText], { type: "application/yaml;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename.endsWith(".yaml") ? filename : `${filename}.yaml`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div data-testid="yaml-viewer" className="rounded-xl border border-[var(--border)] bg-[var(--surface)] overflow-hidden">
      <div className="px-4 py-2.5 border-b border-[var(--border)] flex flex-wrap items-center justify-between gap-2">
        <label className="inline-flex items-center gap-2 text-xs cursor-pointer select-none">
          <input
            type="checkbox"
            checked={hideManagedFields}
            onChange={(e) => setHideManagedFields(e.target.checked)}
            className="rounded border-[var(--border)]"
          />
          <span>{t("resources.hideManagedFields")}</span>
        </label>

        <div className="flex items-center gap-2">
          <Button type="button" size="sm" onClick={() => void handleCopy()}>
            {copied ? <Check className="w-3.5 h-3.5 text-emerald-500" /> : <Copy className="w-3.5 h-3.5" />}
            <span>{copied ? t("resources.copied") : t("resources.copyYaml")}</span>
          </Button>
          <Button type="button" size="sm" onClick={handleDownload}>
            <Download className="w-3.5 h-3.5" />
            <span>{t("resources.downloadYaml")}</span>
          </Button>
        </div>
      </div>

      <div ref={editorHostRef} data-testid="yaml-editor-host" />
    </div>
  );
}
