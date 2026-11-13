#!/usr/bin/env python3
"""Run as a cluster administrator; credentials never pass through stdout/files."""
import base64
import argparse
import json
from pathlib import Path
import subprocess
import sys

SERVER = "https://api.c-liwest-test1.ocp.liwest.at:6443"
NAMESPACE = "liwest-debugging"
SECRET = "kubekit-openshift"
CONTEXT = None
IMPERSONATE_USER = None


def oc(*args, payload=None):
    result = subprocess.run(
        ["oc", *(["--context", CONTEXT] if CONTEXT else []),
         *(["--as", IMPERSONATE_USER] if IMPERSONATE_USER else []),
         *args, "--request-timeout=15s"],
        input=None if payload is None else json.dumps(payload),
        text=True, capture_output=True,
    )
    if result.returncode:
        # Do not echo server/admission errors that could repeat secret contents.
        raise RuntimeError(f"oc {' '.join(args[:2])} failed (exit {result.returncode}); check context and RBAC")
    return result.stdout


def main():
    if oc("whoami", "--show-server").strip().rstrip("/") != SERVER:
        raise RuntimeError(f"Select a cluster-admin context for {SERVER} first")
    if oc("auth", "can-i", "create", "oauthclients.oauth.openshift.io").strip() != "yes":
        raise RuntimeError("The selected user cannot create OAuthClients; a cluster administrator is required")
    secret = json.loads(oc("-n", NAMESPACE, "get", "secret", SECRET, "-o", "json"))
    client_secret = base64.b64decode(secret["data"]["clientSecret"], validate=True).decode("ascii")
    if len(client_secret) < 32 or client_secret.strip() != client_secret:
        raise RuntimeError("The OAuth client secret must contain at least 32 characters without surrounding whitespace")
    resource = json.loads(Path(__file__).with_name("oauthclient.template.json").read_text())
    existing = oc("get", "oauthclient", resource["metadata"]["name"], "--ignore-not-found", "-o", "json")
    if existing.strip():
        current = json.loads(existing)
        if (current.get("secret") != client_secret or
                current.get("redirectURIs") != resource["redirectURIs"] or
                current.get("grantMethod") != resource["grantMethod"]):
            raise RuntimeError("OAuthClient already exists with different settings; inspect it before changing credentials")
        print("OAuthClient already matches the namespace Secret and callback URL.")
        return
    resource["secret"] = client_secret
    oc("create", "-f", "-", payload=resource)
    print(f"OAuthClient {resource['metadata']['name']} created with the namespace Secret and exact callback URL.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--context", help="Existing admin context for the target cluster; does not switch the current context")
    parser.add_argument("--as", dest="impersonate_user", help="Explicitly authorized OpenShift impersonation identity")
    arguments = parser.parse_args()
    CONTEXT = arguments.context
    IMPERSONATE_USER = arguments.impersonate_user
    try:
        main()
    except (RuntimeError, ValueError, KeyError) as error:
        sys.exit(str(error))
