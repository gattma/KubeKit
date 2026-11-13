import { parseDocument, stringify, LineCounter } from "yaml";
import {
  reseal,
  type Field,
  type SealedManifest,
  type Certificate,
} from "./sealedCrypto";

type ObjectMap = Record<string, unknown>;
function object(value: unknown, label: string): ObjectMap {
  if (!value || typeof value !== "object" || Array.isArray(value))
    throw new Error(`${label} muss ein Mapping sein.`);
  return value as ObjectMap;
}
function stringMap(value: unknown, label: string): Record<string, string> {
  const result = object(value, label);
  if (Object.values(result).some((v) => typeof v !== "string"))
    throw new Error(`${label} darf nur Zeichenketten enthalten.`);
  return result as Record<string, string>;
}
export function secretYAML(manifest: SealedManifest, fields: Field[]): string {
  const template = (manifest.spec.template || {}) as ObjectMap;
  const metadata = (template.metadata || {}) as ObjectMap;
  return stringify(
    {
      apiVersion: "v1",
      kind: "Secret",
      metadata: {
        name: manifest.metadata.name,
        namespace: manifest.metadata.namespace,
        ...(metadata.labels ? { labels: metadata.labels } : {}),
        ...(metadata.annotations ? { annotations: metadata.annotations } : {}),
      },
      type: template.type ?? "Opaque",
      ...(template.immutable !== undefined
        ? { immutable: template.immutable }
        : {}),
      data: Object.fromEntries(
        fields
          .filter((f) => f.encoding === "base64")
          .map((f) => [f.key, f.value]),
      ),
      stringData: Object.fromEntries(
        fields
          .filter((f) => f.encoding === "text")
          .map((f) => [f.key, f.value]),
      ),
    },
    { lineWidth: 0 },
  );
}
export function parseSecretYAML(text: string) {
  const lineCounter = new LineCounter();
  const doc = parseDocument(text, { lineCounter, uniqueKeys: true });
  if (doc.errors.length) throw new Error(doc.errors[0].message);
  const secret = object(doc.toJS({ maxAliasCount: 0 }), "Secret");
  for (const key of Object.keys(secret))
    if (
      ![
        "apiVersion",
        "kind",
        "metadata",
        "type",
        "immutable",
        "data",
        "stringData",
      ].includes(key)
    )
      throw new Error(`Nicht unterstütztes Secret-Feld: ${key}.`);
  if (secret.apiVersion !== "v1" || secret.kind !== "Secret")
    throw new Error("Erwartet wird apiVersion: v1 und kind: Secret.");
  const metadata = object(secret.metadata, "metadata");
  const { name, namespace } = metadata;
  if (
    typeof name !== "string" ||
    name.length > 253 ||
    !/^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$/.test(
      name,
    )
  )
    throw new Error(
      "metadata.name muss ein gültiger Kubernetes-Name sein: 1–253 Kleinbuchstaben, Ziffern, Bindestriche oder Punkte; Segmente beginnen und enden alphanumerisch.",
    );
  if (
    typeof namespace !== "string" ||
    namespace.length > 63 ||
    !/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(namespace)
  )
    throw new Error(
      "metadata.namespace muss ein gültiger Namespace sein: 1–63 Kleinbuchstaben, Ziffern oder Bindestriche; Anfang und Ende alphanumerisch.",
    );
  for (const key of Object.keys(metadata))
    if (!["name", "namespace", "labels", "annotations"].includes(key))
      throw new Error(`Nicht unterstütztes Metadatenfeld: ${key}.`);
  for (const key of ["labels", "annotations"])
    if (metadata[key] !== undefined)
      stringMap(metadata[key], `metadata.${key}`);
  if (
    secret.type !== undefined &&
    (typeof secret.type !== "string" || !secret.type)
  )
    throw new Error("type muss eine nicht leere Zeichenkette sein.");
  if (secret.immutable !== undefined && typeof secret.immutable !== "boolean")
    throw new Error("immutable muss ein Boolean sein.");
  const fields = new Map<string, Field>();
  for (const [section, encoding] of [
    ["data", "base64"],
    ["stringData", "text"],
  ] as const) {
    const values =
      secret[section] === undefined ? {} : stringMap(secret[section], section);
    for (const [key, value] of Object.entries(values)) {
      if (!/^[A-Za-z0-9._-]{1,253}$/.test(key))
        throw new Error(`Ungültiger Datenfeldname: ${key}.`);
      if (
        encoding === "base64" &&
        !/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(
          value,
        )
      )
        throw new Error(`data.${key}: Ungültiges Base64.`);
      fields.set(key, { id: key, key, value, encoding, visible: true });
    }
  }
  return {
    secret,
    metadata,
    target: { name, namespace },
    fields: [...fields.values()],
  };
}
export async function resealSecretYAML(
  text: string,
  original: SealedManifest,
  cert: Certificate,
) {
  const { secret, metadata, target, fields } = parseSecretYAML(text);
  try {
    const manifest = structuredClone(original);
    manifest.metadata.name = target.name;
    manifest.metadata.namespace = target.namespace;
    const template = (manifest.spec.template || {}) as ObjectMap;
    const templateMetadata = (template.metadata || {}) as ObjectMap;
    for (const key of ["labels", "annotations"]) {
      delete templateMetadata[key];
      if (metadata[key] !== undefined) templateMetadata[key] = metadata[key];
    }
    templateMetadata.name = target.name;
    templateMetadata.namespace = target.namespace;
    template.metadata = templateMetadata;
    template.type = secret.type ?? "Opaque";
    delete template.immutable;
    if (secret.immutable !== undefined) template.immutable = secret.immutable;
    manifest.spec.template = template;
    return await reseal(manifest, fields, cert);
  } finally {
    fields.forEach((f) => {
      f.value = "";
    });
  }
}
