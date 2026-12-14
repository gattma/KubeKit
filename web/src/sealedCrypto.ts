import "reflect-metadata";
import { X509Certificate } from "@peculiar/x509";
import * as asn1 from "asn1js";
import { stringify } from "yaml";

export type SealedManifest = {
  apiVersion: string;
  kind: string;
  metadata: {
    name: string;
    namespace: string;
    annotations?: Record<string, string>;
    [key: string]: unknown;
  };
  spec: {
    encryptedData?: Record<string, string>;
    data?: unknown;
    [key: string]: unknown;
  };
  [key: string]: unknown;
};
export type Certificate = {
  name: string;
  pem: string;
  fingerprint: string;
  notBefore: number;
  notAfter: number;
  publicKey: CryptoKey;
};
export type KeyMaterial = {
  name: string;
  privateKey: string;
  certificate: string;
};
export type Field = {
  id: string;
  key: string;
  value: string;
  encoding: "text" | "base64";
  visible: boolean;
};
const encoder = new TextEncoder();
const rsaAlgorithm = { name: "RSA-OAEP", hash: "SHA-256" };
function owned(bytes: Uint8Array): ArrayBuffer {
  return new Uint8Array(bytes).buffer;
}
export function requireCrypto() {
  if (!globalThis.crypto?.subtle)
    throw new Error(
      "Web Crypto benötigt HTTPS oder localhost. Bitte den lokalen Port-Forward verwenden.",
    );
}
export function base64(bytes: Uint8Array): string {
  let text = "";
  for (let i = 0; i < bytes.length; i += 8192)
    text += String.fromCharCode(...bytes.subarray(i, i + 8192));
  return btoa(text);
}
export function fromBase64(value: string): Uint8Array {
  if (
    !/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(
      value,
    )
  )
    throw new Error("Ungültiges Base64.");
  const decoded = atob(value);
  return Uint8Array.from(decoded, (c) => c.charCodeAt(0));
}
export function scope(
  manifest: SealedManifest,
): "strict" | "namespace-wide" | "cluster-wide" {
  const a = manifest.metadata.annotations || {};
  if (a["sealedsecrets.bitnami.com/cluster-wide"] === "true")
    return "cluster-wide";
  if (a["sealedsecrets.bitnami.com/namespace-wide"] === "true")
    return "namespace-wide";
  return "strict";
}
export function binding(manifest: SealedManifest): Uint8Array {
  const s = scope(manifest);
  return encoder.encode(
    s === "cluster-wide"
      ? ""
      : s === "namespace-wide"
        ? manifest.metadata.namespace
        : `${manifest.metadata.namespace}/${manifest.metadata.name}`,
  );
}
export function editable(manifest: SealedManifest): boolean {
  return (
    manifest.apiVersion === "bitnami.com/v1alpha1" &&
    manifest.kind === "SealedSecret" &&
    !!manifest.metadata?.name &&
    !!manifest.metadata.namespace &&
    manifest.spec?.data == null &&
    !!manifest.spec.encryptedData &&
    typeof manifest.spec.encryptedData === "object" &&
    !Array.isArray(manifest.spec.encryptedData) &&
    Object.values(manifest.spec.encryptedData).every(
      (v) => typeof v === "string",
    )
  );
}
export async function certificate(
  name: string,
  pem: string,
): Promise<Certificate> {
  requireCrypto();
  const cert = new X509Certificate(pem);
  const publicKey = await crypto.subtle.importKey(
    "spki",
    cert.publicKey.rawData,
    rsaAlgorithm,
    false,
    ["encrypt"],
  );
  const hash = new Uint8Array(
    await crypto.subtle.digest("SHA-256", cert.rawData),
  );
  return {
    name,
    pem,
    publicKey,
    fingerprint: Array.from(hash, (b) => b.toString(16).padStart(2, "0")).join(
      ":",
    ),
    notBefore: cert.notBefore.getTime(),
    notAfter: cert.notAfter.getTime(),
  };
}
export function preferredCertificate(
  certs: Certificate[],
  now = Date.now(),
): Certificate | undefined {
  return certs
    .filter((c) => c.notBefore <= now && now <= c.notAfter)
    .sort(
      (a, b) => b.notBefore - a.notBefore || a.name.localeCompare(b.name),
    )[0];
}
async function privateKey(pem: string): Promise<CryptoKey> {
  requireCrypto();
  const match = pem
    .trim()
    .match(
      /^-----BEGIN (RSA PRIVATE KEY|PRIVATE KEY)-----\s*([A-Za-z0-9+/=\s]+)-----END \1-----$/,
    );
  if (!match)
    throw new Error(
      "Erwartet wird ein unverschlüsselter RSA-Schlüssel im PKCS#1- oder PKCS#8-PEM-Format.",
    );
  const der = fromBase64(match[2].replace(/\s/g, ""));
  let pkcs8: ArrayBuffer | undefined;
  try {
    if (match[1] === "RSA PRIVATE KEY") {
      const parsed = asn1.fromBER(owned(der));
      if (
        parsed.offset !== der.length ||
        !(parsed.result instanceof asn1.Sequence)
      )
        throw new Error("Ungültiger RSA-Schlüssel.");
      pkcs8 = new asn1.Sequence({
        value: [
          new asn1.Integer({ value: 0 }),
          new asn1.Sequence({
            value: [
              new asn1.ObjectIdentifier({ value: "1.2.840.113549.1.1.1" }),
              new asn1.Null(),
            ],
          }),
          new asn1.OctetString({ valueHex: owned(der) }),
        ],
      }).toBER(false);
    } else {
      pkcs8 = owned(der);
    }
    return await crypto.subtle.importKey("pkcs8", pkcs8, rsaAlgorithm, false, [
      "decrypt",
    ]);
  } finally {
    der.fill(0);
    if (pkcs8) new Uint8Array(pkcs8).fill(0);
  }
}
export async function importKeys(
  material: KeyMaterial[],
): Promise<{ keys: CryptoKey[]; errors: string[] }> {
  const keys: CryptoKey[] = [];
  const errors: string[] = [];
  for (const item of material) {
    try {
      const key = await privateKey(item.privateKey);
      const cert = await certificate(item.name, item.certificate);
      const challenge = crypto.getRandomValues(new Uint8Array(32));
      const sealed = await crypto.subtle.encrypt(
        rsaAlgorithm,
        cert.publicKey,
        owned(challenge),
      );
      const opened = new Uint8Array(
        await crypto.subtle.decrypt(rsaAlgorithm, key, sealed),
      );
      const matches =
        opened.length === challenge.length &&
        opened.every((v, i) => v === challenge[i]);
      opened.fill(0);
      challenge.fill(0);
      if (!matches)
        throw new Error("Schlüssel und Zertifikat passen nicht zusammen.");
      keys.push(key);
    } catch {
      errors.push(
        `${item.name}: RSA-Schlüssel oder Zertifikat ungültig beziehungsweise nicht zusammengehörig.`,
      );
    } finally {
      item.privateKey = "";
    }
  }
  return { keys, errors };
}
export async function decryptValue(
  value: string,
  keys: CryptoKey[],
  label: Uint8Array,
): Promise<Uint8Array> {
  const bytes = fromBase64(value);
  if (bytes.length < 2) throw new Error("Ciphertext ist zu kurz.");
  const size = (bytes[0] << 8) | bytes[1];
  if (size === 0 || bytes.length < 2 + size + 16)
    throw new Error("Ciphertext ist beschädigt.");
  for (const key of keys) {
    let session: Uint8Array | undefined;
    try {
      session = new Uint8Array(
        await crypto.subtle.decrypt(
          { name: "RSA-OAEP", label: owned(label) },
          key,
          owned(bytes.subarray(2, 2 + size)),
        ),
      );
      if (session.length !== 32) continue;
      const aes = await crypto.subtle.importKey(
        "raw",
        owned(session),
        "AES-GCM",
        false,
        ["decrypt"],
      );
      return new Uint8Array(
        await crypto.subtle.decrypt(
          { name: "AES-GCM", iv: new Uint8Array(12), tagLength: 128 },
          aes,
          owned(bytes.subarray(2 + size)),
        ),
      );
    } catch {
      /* Rotation: try each available controller key. */
    } finally {
      session?.fill(0);
    }
  }
  throw new Error(
    "Keiner der verfügbaren Schlüssel kann diesen Wert mit der vorhandenen Namespace-/Namensbindung entschlüsseln.",
  );
}
export async function encryptValue(
  value: Uint8Array,
  key: CryptoKey,
  label: Uint8Array,
): Promise<string> {
  const session = crypto.getRandomValues(new Uint8Array(32));
  try {
    const aes = await crypto.subtle.importKey(
      "raw",
      owned(session),
      "AES-GCM",
      false,
      ["encrypt"],
    );
    const rsa = new Uint8Array(
      await crypto.subtle.encrypt(
        { name: "RSA-OAEP", label: owned(label) },
        key,
        owned(session),
      ),
    );
    const data = new Uint8Array(
      await crypto.subtle.encrypt(
        { name: "AES-GCM", iv: new Uint8Array(12), tagLength: 128 },
        aes,
        owned(value),
      ),
    );
    if (rsa.length > 65535) throw new Error("RSA-Schlüssel ist zu groß.");
    const output = new Uint8Array(2 + rsa.length + data.length);
    output[0] = rsa.length >> 8;
    output[1] = rsa.length & 255;
    output.set(rsa, 2);
    output.set(data, 2 + rsa.length);
    return base64(output);
  } finally {
    session.fill(0);
  }
}
export async function decryptManifest(
  manifest: SealedManifest,
  keys: CryptoKey[],
): Promise<Field[]> {
  return readFields(manifest, (_, value) => decryptValue(value, keys, binding(manifest)));
}

export function serverFields(manifest: SealedManifest, values: Record<string, string>) {
  return readFields(manifest, (key) => {
    if (!Object.hasOwn(values, key) || typeof values[key] !== "string")
      throw new Error("Unvollständige Antwort.");
    return fromBase64(values[key]);
  });
}

async function readFields(
  manifest: SealedManifest,
  read: (key: string, value: string) => Uint8Array | Promise<Uint8Array>,
): Promise<Field[]> {
  if (!editable(manifest))
    throw new Error("Nur spec.encryptedData wird unterstützt.");
  const fields: Field[] = [];
  try {
    for (const [key, value] of Object.entries(manifest.spec.encryptedData!)) {
      let plain: Uint8Array | undefined;
      try {
        plain = await read(key, value);
        let text: string;
        let encoding: Field["encoding"] = "text";
        try {
          text = new TextDecoder("utf-8", {
            fatal: true,
            ignoreBOM: true,
          }).decode(plain);
        } catch {
          text = base64(plain);
          encoding = "base64";
        }
        fields.push({
          id: crypto.randomUUID(),
          key,
          value: text,
          encoding,
          visible: false,
        });
      } catch {
        throw new Error(
          `Datenfeld „${key}“ konnte nicht entschlüsselt werden. Kein bearbeitbarer Teilstand wurde übernommen.`,
        );
      } finally {
        plain?.fill(0);
      }
    }
    return fields;
  } catch (e) {
    fields.forEach((f) => {
      f.value = "";
    });
    throw e;
  }
}
export function fieldBytes(
  field: Pick<Field, "value" | "encoding">,
): Uint8Array {
  return field.encoding === "base64"
    ? fromBase64(field.value)
    : encoder.encode(field.value);
}
export function convertEncoding(
  field: Field,
  encoding: Field["encoding"],
): string {
  const bytes = fieldBytes(field);
  try {
    return encoding === "base64"
      ? base64(bytes)
      : new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(
          bytes,
        );
  } finally {
    bytes.fill(0);
  }
}
export async function reseal(
  manifest: SealedManifest,
  fields: Field[],
  cert: Certificate,
): Promise<SealedManifest> {
  if (!editable(manifest))
    throw new Error("Nicht unterstütztes SealedSecret-Format.");
  if (cert.notBefore > Date.now() || cert.notAfter < Date.now())
    throw new Error("Das ausgewählte Zertifikat ist aktuell nicht gültig.");
  const seen = new Set<string>();
  const encrypted: Record<string, string> = Object.create(null);
  for (const field of fields) {
    if (!/^[A-Za-z0-9._-]{1,253}$/.test(field.key))
      throw new Error(
        "Datenfeldnamen müssen 1–253 Zeichen aus A–Z, a–z, 0–9, Punkt, Bindestrich oder Unterstrich enthalten.",
      );
    if (seen.has(field.key))
      throw new Error(`Datenfeld „${field.key}“ ist doppelt vorhanden.`);
    seen.add(field.key);
  }
  for (const field of fields) {
    const bytes = fieldBytes(field);
    try {
      encrypted[field.key] = await encryptValue(
        bytes,
        cert.publicKey,
        binding(manifest),
      );
    } finally {
      bytes.fill(0);
    }
  }
  const result = structuredClone(manifest);
  result.spec.encryptedData = encrypted;
  delete result.status;
  for (const key of [
    "uid",
    "resourceVersion",
    "generation",
    "creationTimestamp",
    "deletionTimestamp",
    "deletionGracePeriodSeconds",
    "managedFields",
    "selfLink",
    "ownerReferences",
    "finalizers",
    "generateName",
  ])
    delete result.metadata[key];
  if (result.metadata.annotations)
    delete result.metadata.annotations[
      "kubectl.kubernetes.io/last-applied-configuration"
    ];
  return result;
}
export function manifestYAML(manifest: SealedManifest): string {
  return stringify(manifest, { lineWidth: 0 });
}
