import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { parse } from "yaml";
import {
  base64,
  binding,
  certificate,
  decryptManifest,
  decryptValue,
  editable,
  fieldBytes,
  fromBase64,
  importKeys,
  manifestYAML,
  preferredCertificate,
  reseal,
  scope,
  serverFields,
  type Field,
  type KeyMaterial,
  type SealedManifest,
} from "./sealedCrypto";

const cwd = fileURLToPath(
  new URL("../../tests/sealed-compat/", import.meta.url),
);
function upstream(mode: string, input?: unknown): string {
  return execFileSync(
    process.env.CM_COMPAT_BIN || "go",
    process.env.CM_COMPAT_BIN ? [mode] : ["run", ".", mode],
    {
      cwd,
      input: input ? JSON.stringify(input) : undefined,
      encoding: "utf8",
      stdio: "pipe",
      maxBuffer: 8 * 1024 * 1024,
    },
  );
}
const fixture = JSON.parse(upstream("generate")) as {
  keys: KeyMaterial[];
  manifests: SealedManifest[];
  values: Record<string, string>;
};
test("server fields preserve bytes, stay masked and reject incomplete responses", async () => {
  const manifest = fixture.manifests[0];
  const fields = await serverFields(manifest, fixture.values);
  assert.ok(fields.every((field) => !field.visible));
  assert.equal(fields.find((field) => field.key === "binary")?.encoding, "base64");
  const cert = await certificate("current", fixture.keys[1].certificate);
  const result = await resealSecretYAML(secretYAML(manifest, fields), manifest, cert);
  const verified = upstream("verify", {
    key: fixture.keys[1].privateKey,
    data: result.spec.encryptedData,
    label: new TextDecoder().decode(binding(result)),
  });
  assert.deepEqual(JSON.parse(verified), fixture.values);
  await assert.rejects(serverFields(manifest, { binary: "AA==" }));
});

for (const manifest of fixture.manifests) {
  test(`upstream compatibility: ${scope(manifest)}, rotation, binary, empty, reseal`, async () => {
    const material = structuredClone(fixture.keys);
    const imported = await importKeys(material);
    assert.equal(imported.errors.length, 0);
    assert.equal(imported.keys.length, 2);
    assert.ok(material.every((k) => k.privateKey === ""));
    assert.ok(imported.keys.every((k) => !k.extractable));
    const fields = await decryptManifest(manifest, imported.keys);
    for (const field of fields)
      assert.equal(base64(fieldBytes(field)), fixture.values[field.key]);
    assert.equal(fields.find((f) => f.key === "binary")?.encoding, "base64");
    assert.ok(fields.every((f) => !f.visible));
    const current = await certificate("current", fixture.keys[1].certificate);
    const old = await certificate("old", fixture.keys[0].certificate);
    assert.equal(preferredCertificate([old, current])?.name, "current");
    assert.equal(preferredCertificate([old]), undefined);
    const edited = fields
      .filter((f) => f.key !== "empty")
      .map((f) => (f.key === "password" ? { ...f, value: "edited\n✓" } : f));
    edited.push({
      id: "new",
      key: "new_key",
      value: "new",
      encoding: "text",
      visible: false,
    });
    const sealed = await reseal(manifest, edited, current);
    assert.equal(sealed.metadata.uid, undefined);
    assert.equal(sealed.metadata.resourceVersion, undefined);
    assert.deepEqual(sealed.spec.template, manifest.spec.template);
    assert.deepEqual(
      sealed.metadata.annotations,
      manifest.metadata.annotations,
    );
    assert.deepEqual(
      parse(manifestYAML(sealed)),
      JSON.parse(JSON.stringify(sealed)),
    );
    assert.equal(sealed.spec.encryptedData?.empty, undefined);
    const verified = JSON.parse(
      upstream("verify", {
        key: fixture.keys[1].privateKey,
        data: sealed.spec.encryptedData,
        label: new TextDecoder().decode(binding(manifest)),
      }),
    );
    assert.equal(
      verified.password,
      base64(new TextEncoder().encode("edited\n✓")),
    );
    assert.equal(verified.binary, fixture.values.binary);
    assert.equal(verified.new_key, base64(new TextEncoder().encode("new")));
    const resealed = await reseal(manifest, edited, current);
    assert.notEqual(
      sealed.spec.encryptedData?.password,
      resealed.spec.encryptedData?.password,
      "fresh randomness per encryption",
    );
  });
}
test("wrong scope, wrong keys and tampering fail closed", async () => {
  const imported = await importKeys(structuredClone(fixture.keys));
  const m = fixture.manifests[0];
  const value = m.spec.encryptedData!.password;
  await assert.rejects(decryptValue(value, [], binding(m)));
  await assert.rejects(
    decryptValue(value, imported.keys, new TextEncoder().encode("wrong/name")),
  );
  const bytes = fromBase64(value);
  bytes[bytes.length - 1] ^= 1;
  await assert.rejects(decryptValue(base64(bytes), imported.keys, binding(m)));
  await assert.rejects(decryptValue("AAAA", imported.keys, binding(m)));
  const bad = structuredClone(m);
  bad.spec.encryptedData!.password = "broken";
  await assert.rejects(
    decryptManifest(bad, imported.keys),
    /Kein bearbeitbarer Teilstand/,
  );
  const mismatched = await importKeys([
    { ...fixture.keys[0], certificate: fixture.keys[1].certificate },
  ]);
  assert.equal(mismatched.keys.length, 0);
  assert.equal(mismatched.errors.length, 1);
});
test("validation, template preservation, export metadata and prototype-safe data keys", async () => {
  const manifest = structuredClone(fixture.manifests[0]);
  manifest.status = { ready: true };
  manifest.metadata.annotations![
    "kubectl.kubernetes.io/last-applied-configuration"
  ] = "old";
  const cert = await certificate("current", fixture.keys[1].certificate);
  const make = (key: string): Field => ({
    id: key,
    key,
    value: "",
    encoding: "text",
    visible: false,
  });
  await assert.rejects(
    reseal(manifest, [make("duplicate"), make("duplicate")], cert),
    /doppelt/,
  );
  await assert.rejects(reseal(manifest, [make("invalid key")], cert));
  await assert.rejects(
    reseal(
      manifest,
      [{ ...make("valid"), encoding: "base64", value: "!" }],
      cert,
    ),
  );
  const old = await certificate("old", fixture.keys[0].certificate);
  await assert.rejects(reseal(manifest, [], old), /gültig/);
  const result = await reseal(manifest, [make("__proto__")], cert);
  assert.ok(Object.hasOwn(result.spec.encryptedData!, "__proto__"));
  assert.equal(result.status, undefined);
  assert.equal(
    result.metadata.annotations![
      "kubectl.kubernetes.io/last-applied-configuration"
    ],
    undefined,
  );
  const unsupported = structuredClone(manifest);
  unsupported.spec.data = "legacy";
  assert.equal(editable(unsupported), false);
  await assert.rejects(decryptManifest(unsupported, []));
});

import { secretYAML, parseSecretYAML, resealSecretYAML } from "./secretYAML";
import { stringify } from "yaml";

test("Secret YAML preserves plaintext, binary, metadata and template expressions on reseal", async () => {
  const manifest = structuredClone(fixture.manifests[0]);
  manifest.spec.template = {
    metadata: { labels: { app: "demo" }, annotations: { note: "original" } },
    type: "Opaque",
    immutable: false,
    data: { rendered: '{{ index . "password" }}' },
  };
  const imported = await importKeys(structuredClone(fixture.keys));
  const fields = await decryptManifest(manifest, imported.keys);
  const yaml = secretYAML(manifest, fields);
  const secret = parse(yaml);
  assert.equal(secret.kind, "Secret");
  assert.equal(secret.metadata.name, manifest.metadata.name);
  assert.equal(secret.data.binary, fixture.values.binary);
  assert.equal(secret.metadata.labels.app, "demo");
  assert.equal(secret.immutable, false);
  const parsed = parseSecretYAML(yaml);
  for (const field of parsed.fields)
    assert.equal(base64(fieldBytes(field)), fixture.values[field.key]);
  delete secret.stringData.empty;
  secret.stringData.password = "edited\n✓\n";
  secret.stringData.added = "";
  secret.stringData.__proto__ = "ignored by normal objects";
  Object.defineProperty(secret.stringData, "__proto__", {
    value: "safe",
    enumerable: true,
  });
  secret.data.password = base64(new TextEncoder().encode("overridden"));
  secret.metadata.labels = { app: "changed" };
  delete secret.metadata.annotations;
  secret.type = "kubernetes.io/basic-auth";
  const cert = await certificate("current", fixture.keys[1].certificate);
  const result = await resealSecretYAML(stringify(secret), manifest, cert);
  const template = result.spec.template as Record<string, any>;
  assert.deepEqual(template.metadata.labels, { app: "changed" });
  assert.equal(template.metadata.annotations, undefined);
  assert.equal(template.type, "kubernetes.io/basic-auth");
  assert.equal(template.immutable, false);
  assert.deepEqual(
    template.data,
    (manifest.spec.template as Record<string, unknown>).data,
  );
  assert.equal(scope(result), scope(manifest));
  assert.equal(result.metadata.name, manifest.metadata.name);
  assert.deepEqual(manifest.spec.template, {
    metadata: { labels: { app: "demo" }, annotations: { note: "original" } },
    type: "Opaque",
    immutable: false,
    data: { rendered: '{{ index . "password" }}' },
  });
  const verified = JSON.parse(
    upstream("verify", {
      key: fixture.keys[1].privateKey,
      data: result.spec.encryptedData,
      label: new TextDecoder().decode(binding(manifest)),
    }),
  );
  assert.equal(
    verified.password,
    base64(new TextEncoder().encode("edited\n✓\n")),
  );
  assert.equal(verified.binary, fixture.values.binary);
  assert.equal(verified.added, "");
  assert.equal(verified.empty, undefined);
  assert.equal(verified.__proto__, base64(new TextEncoder().encode("safe")));
});

test("Secret YAML rejects invalid YAML, identities, structures, keys and encodings", () => {
  const manifest = fixture.manifests[0];
  const source = secretYAML(manifest, []);
  const invalid: [string, RegExp][] = [
    ["kind: [", /./],
    [source + "\n---\nkind: Secret\n", /./],
    [source + "\nkind: Secret\n", /unique|duplicate/i],
    ["null", /Mapping/],
  ];
  for (const [text, error] of invalid)
    assert.throws(() => parseSecretYAML(text), error);
  const cases = [
    (s: any) => {
      s.kind = "ConfigMap";
    },
    (s: any) => {
      s.metadata.name = "Invalid Name";
    },
    (s: any) => {
      s.metadata.namespace = "Invalid_Namespace";
    },
    (s: any) => {
      s.metadata.labels = { invalid: 123 };
    },
    (s: any) => {
      s.metadata.annotations = [];
    },
    (s: any) => {
      s.metadata.uid = "ignored?";
    },
    (s: any) => {
      s.type = false;
    },
    (s: any) => {
      s.immutable = "true";
    },
    (s: any) => {
      s.spec = {};
    },
    (s: any) => {
      s.data = { binary: "!" };
    },
    (s: any) => {
      s.data = [];
    },
    (s: any) => {
      s.stringData = { value: 42 };
    },
    (s: any) => {
      s.stringData = { "bad key": "x" };
    },
  ];
  for (const change of cases) {
    const secret = parse(source);
    change(secret);
    assert.throws(() => parseSecretYAML(stringify(secret)));
  }
  const secret = parse(source);
  delete secret.data;
  delete secret.stringData;
  delete secret.type;
  assert.deepEqual(parseSecretYAML(stringify(secret)).fields, []);
});

for (const original of fixture.manifests) {
  test(`Secret YAML target identity and upstream binding: ${scope(original)}`, async () => {
    const imported = await importKeys(structuredClone(fixture.keys));
    const fields = await decryptManifest(original, imported.keys);
    const cert = await certificate("current", fixture.keys[1].certificate);
    const before = structuredClone(original);
    for (const changes of [
      { name: "renamed.secret" },
      { namespace: "another-team" },
      { name: "renamed.secret", namespace: "another-team" },
    ]) {
      const secret = parse(secretYAML(original, fields));
      Object.assign(secret.metadata, changes);
      const result = await resealSecretYAML(stringify(secret), original, cert);
      assert.equal(result.metadata.name, secret.metadata.name);
      assert.equal(result.metadata.namespace, secret.metadata.namespace);
      const template = result.spec.template as Record<string, any>;
      assert.equal(template.metadata.name, secret.metadata.name);
      assert.equal(template.metadata.namespace, secret.metadata.namespace);
      assert.equal(scope(result), scope(original));
      assert.deepEqual(original, before);
      const verify = (label: Uint8Array) =>
        upstream("verify", {
          key: fixture.keys[1].privateKey,
          data: result.spec.encryptedData,
          label: new TextDecoder().decode(label),
        });
      assert.deepEqual(JSON.parse(verify(binding(result))), fixture.values);
      if (base64(binding(result)) !== base64(binding(original)))
        assert.throws(() => verify(binding(original)), /Command failed/);
      // Strict binds name + namespace; namespace-wide only namespace; cluster-wide neither.
      const wrong = structuredClone(result);
      wrong.metadata.namespace = "incorrect-namespace";
      if (scope(result) !== "cluster-wide")
        assert.throws(() => verify(binding(wrong)), /Command failed/);
      wrong.metadata.namespace = result.metadata.namespace;
      wrong.metadata.name = "incorrect-name";
      if (scope(result) === "strict")
        assert.throws(() => verify(binding(wrong)), /Command failed/);
      else assert.deepEqual(JSON.parse(verify(binding(wrong))), fixture.values);
    }
  });
}

test("Secret YAML validates Kubernetes target names", () => {
  const source = parse(secretYAML(fixture.manifests[0], []));
  for (const key of ["name", "namespace"]) {
    for (const value of [
      undefined,
      null,
      42,
      "",
      "UPPER",
      "has space",
      "-start",
      "end-",
      "a_b",
      "a/b",
    ]) {
      const secret = structuredClone(source);
      secret.metadata[key] = value;
      assert.throws(
        () => parseSecretYAML(stringify(secret)),
        new RegExp(`metadata.${key}`),
      );
    }
  }
  for (const value of ["a".repeat(254), "a..b", ".start", "end."]) {
    const secret = structuredClone(source);
    secret.metadata.name = value;
    assert.throws(() => parseSecretYAML(stringify(secret)), /metadata.name/);
  }
  for (const value of ["a".repeat(64), "has.dot"]) {
    const secret = structuredClone(source);
    secret.metadata.namespace = value;
    assert.throws(
      () => parseSecretYAML(stringify(secret)),
      /metadata.namespace/,
    );
  }
  source.metadata.name = "a".repeat(253);
  source.metadata.namespace = "a".repeat(63);
  assert.equal(parseSecretYAML(stringify(source)).target.name.length, 253);
});
