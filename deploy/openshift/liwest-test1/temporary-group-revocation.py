#!/usr/bin/env python3
"""Temporarily revoke one membership, optionally retain login via a fallback group, then restore."""
import argparse
from datetime import datetime, timezone
import json
import signal
import subprocess
import time

SERVER = "https://api.c-liwest-test1.ocp.liwest.at:6443"


def oc(*args, payload=None):
    result = subprocess.run(
        ["oc", "--as=system:admin", *args, "--request-timeout=10s"],
        input=None if payload is None else json.dumps(payload),
        capture_output=True, text=True, timeout=15,
    )
    if result.returncode:
        raise RuntimeError(f"oc {args[0]} failed (exit {result.returncode})")
    return result.stdout


def get_group(name):
    return json.loads(oc("get", "group", name, "-o", "json"))


def guard(group):
    return [
        {"op": "test", "path": "/metadata/uid", "value": group["metadata"]["uid"]},
        {"op": "test", "path": "/metadata/resourceVersion", "value": group["metadata"]["resourceVersion"]},
    ]


def patch_group(name, patch):
    oc("patch", "group", name, "--type=json", "--patch-file=/dev/stdin", payload=patch)


def log(event, **details):
    print(json.dumps({"event": event, "at": datetime.now(timezone.utc).isoformat(), **details}), flush=True)


def restore(name, user, uid):
    for attempt in range(5):
        try:
            current = get_group(name)
            if current["metadata"]["uid"] != uid:
                raise ValueError("Group identity changed; refusing to mutate a replacement group")
            if user not in (current.get("users") or []):
                addition = ({"op": "add", "path": "/users/-", "value": user}
                            if "users" in current and current["users"] is not None
                            else {"op": "add", "path": "/users", "value": [user]})
                patch_group(name, guard(current) + [addition])
            verified = get_group(name)
            if user not in (verified.get("users") or []):
                raise RuntimeError("Restoration verification failed")
            log("membership-restored", group=name, user=user)
            return
        except (RuntimeError, subprocess.TimeoutExpired):
            if attempt == 4:
                raise
            time.sleep(2)


def remove_added_membership(name, user, uid):
    for attempt in range(5):
        try:
            current = get_group(name)
            if current["metadata"]["uid"] != uid:
                raise ValueError("Fallback group identity changed; refusing to mutate a replacement")
            members = current.get("users") or []
            if user in members:
                index = members.index(user)
                patch_group(name, guard(current) + [
                    {"op": "test", "path": f"/users/{index}", "value": user},
                    {"op": "remove", "path": f"/users/{index}"},
                ])
            if user in (get_group(name).get("users") or []):
                raise RuntimeError("Fallback cleanup verification failed")
            log("temporary-fallback-removed", group=name, user=user)
            return
        except (RuntimeError, subprocess.TimeoutExpired):
            if attempt == 4:
                raise
            time.sleep(2)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--group", required=True)
    parser.add_argument("--user", required=True)
    parser.add_argument("--seconds", type=int, default=180)
    parser.add_argument("--fallback-group", help="Temporarily add this allowed login group before revocation; restore its original membership afterwards")
    parser.add_argument("--dry-run", action="store_true", help="Verify preconditions without modifying memberships")
    args = parser.parse_args()
    if not 60 <= args.seconds <= 180:
        parser.error("The test window must be between 60 and 180 seconds")
    if oc("whoami", "--show-server").strip().rstrip("/") != SERVER:
        raise RuntimeError("Wrong cluster; no membership changed")
    original = get_group(args.group)
    members = original.get("users") or []
    if members.count(args.user) != 1:
        raise RuntimeError("Expected exactly one current membership; no membership changed")
    fallback = None
    fallback_was_member = False
    if args.fallback_group:
        if args.fallback_group == args.group:
            raise RuntimeError("Primary and fallback groups must differ")
        fallback = get_group(args.fallback_group)
        fallback_was_member = args.user in (fallback.get("users") or [])
        deployment = json.loads(oc("-n", "liwest-debugging", "get", "deployment", "kubekit", "-o", "json"))
        env = {e["name"]: e.get("value") for c in deployment["spec"]["template"]["spec"]["containers"]
               if c["name"] == "server" for e in c.get("env", [])}
        allowed = set(json.loads(env["AUTH_OPENSHIFT_ALLOWED_GROUPS"]))
        if not {args.group, args.fallback_group}.issubset(allowed):
            raise RuntimeError("Both groups must already be allowed for KubeKit login; no membership changed")
    if args.dry_run:
        log("preconditions-verified", user=args.user, primaryGroup=args.group,
            fallbackGroup=args.fallback_group, fallbackOriginallyPresent=fallback_was_member)
        return
    index = members.index(args.user)
    removal = guard(original) + [
        {"op": "test", "path": f"/users/{index}", "value": args.user},
        {"op": "remove", "path": f"/users/{index}"},
    ]
    # Arm restoration before making the request, including ambiguous timeouts.
    try:
        if fallback is not None and not fallback_was_member:
            restore(args.fallback_group, args.user, fallback["metadata"]["uid"])
            # Allow the added login group to propagate before removing the old one.
            time.sleep(5)
        patch_group(args.group, removal)
        after = get_group(args.group)
        if args.user in (after.get("users") or []):
            raise RuntimeError("Removal verification failed")
        log("membership-revoked", group=args.group, user=args.user,
            fallbackGroup=args.fallback_group, restoreAfterSeconds=args.seconds)
        until = time.monotonic() + args.seconds
        while time.monotonic() < until:
            time.sleep(min(5, max(0, until - time.monotonic())))
    finally:
        # Restore the original admission first, then remove only a fallback that
        # was absent originally. Never leave a gap in admitted membership.
        restore(args.group, args.user, original["metadata"]["uid"])
        if fallback is not None and not fallback_was_member:
            remove_added_membership(args.fallback_group, args.user, fallback["metadata"]["uid"])


if __name__ == "__main__":
    def terminate(_signal, _frame):
        raise KeyboardInterrupt()
    signal.signal(signal.SIGTERM, terminate)
    main()
