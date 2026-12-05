#!/usr/bin/env python3
"""Require actual Go test execution for the Ubuntu candidate build.

This gate covers automated candidate checks. Installed-service, desktop,
authorization, and package lifecycle acceptance remain separate evidence.
"""
import argparse
from collections import Counter
import json
from pathlib import Path
import sys


CORE = "nextbox/internal/core."
APP = "nextbox/internal/app."
CONFIG = "nextbox/internal/config."
SERVICE = "nextbox/internal/service."
SUITES = {
    "build": [
        CORE + name for name in (
            "TestURLMeasuresThroughNode", "TestChainCarriesTraffic", "TestSelectProxy",
            "TestRuntimeBusyPortAndIndependentStop", "TestNaiveStartsOutsideDevelopmentCache",
            "TestLocalProtocolTraffic",
            "TestDNSTransportsGeneratedConfig", "TestDNSTransportsLocalTraffic",
            "TestDNSTLSRejectsUntrustedCertificate",
            "TestSubscriptionDNSResolversLocalTraffic",
            "TestSubscriptionDNSRemoteIsolationLocalTraffic",
            "TestRoutingModesLocalTraffic", "TestRoutingRuleOrderLocalTraffic",
            "TestRoutingAdsAllModesLocalTraffic", "TestRoutingScenesLocalTraffic",
            "TestURLCancellationReleasesTemporaryCoreKeepsMainStream",
            "TestTCPPingCancellationDoesNotStartQueuedNodes",
            "TestConnectionsDoesNotExposeUIDAsProgram",
        )
    ] + [
        APP + name for name in (
            "TestRuleSetURLFormatsUpdateTrafficAndPreserveOnFailure",
            "TestRuleSetURLRejectsCorruptBinaryWithoutReplacing",
            "TestRuleSetURLRejectsInvalidStructuredContent",
            "TestRuleSetURLStructuredErrorsKeepUsableResource",
            "TestRuleSetURLNormalizesTextSources",
            "TestCheckUpdateControlledResponses",
            "TestCheckUpdateUsesRunningCoreWithoutDirectFallback",
        )
    ] + [
        CORE + "TestLocalProtocolTraffic/" + name for name in (
            "shadowsocks", "vmess", "vless-ws-tls", "vless-reality", "vless-vision-tls",
            "vless-reality-vision", "trojan", "hysteria2", "tuic", "anytls", "http",
            "socks", "naive-h2", "naive-h3", "shadowtls",
        )
    ] + [
        CORE + "TestLocalProtocolTraffic/" + name + "/" + mode
        for name in ("vless-reality", "vless-vision-tls", "vless-reality-vision")
        for mode in ("main", "latency")
    ] + [
        APP + "TestRuleSetURLFormatsUpdateTrafficAndPreserveOnFailure/" + name
        for name in ("srs", "source-json", "clash", "plain")
    ] + [
        CORE + "TestDNSTransportsGeneratedConfig/" + name
        for name in ("udp", "tcp", "tls", "quic", "https", "h3")
    ] + [
        CORE + "TestDNSTransportsLocalTraffic/" + name
        for name in ("udp", "tcp", "tls", "https")
    ] + [
        CORE + "TestDNSTLSRejectsUntrustedCertificate/" + name
        for name in ("tls", "https")
    ] + [
        CORE + "TestSubscriptionDNSResolversLocalTraffic/" + name
        for name in ("main", "latency")
    ] + [
        CORE + "TestSubscriptionDNSRemoteIsolationLocalTraffic/" + name
        for name in ("selected-a", "selected-b", "edited-a", "b-after-a-edit")
    ] + [
        CORE + "TestRoutingModesLocalTraffic/" + name
        for name in ("rule", "global", "direct")
    ] + [
        CORE + "TestRoutingRuleOrderLocalTraffic/" + name
        for name in ("direct-before-proxy", "proxy-before-direct", "block-before-proxy", "proxy-before-block")
    ] + [
        CORE + "TestRoutingAdsAllModesLocalTraffic/" + name
        for name in ("rule", "global", "direct")
    ] + [
        CORE + "TestRoutingScenesLocalTraffic/" + name
        for name in ("enabled", "disabled", "policy-target")
    ] + [
        APP + "TestRuleSetURLStructuredErrorsKeepUsableResource/" + name
        for name in (
            "bom-html", "json-api-error", "json-unknown-field", "json-invalid-rule",
            "json-array", "json-malformed", "json-line-comment-error", "line-comment-html-error",
        )
    ] + [
        APP + "TestRuleSetURLNormalizesTextSources/" + name
        for name in (
            "bom-source-json", "bom-source-json-line-comment", "bom-source-json-block-comment",
            "bom-source-json-mixed-comments", "bom-clash", "bom-plain",
            "clash-line-comment", "plain-line-comment", "bom-clash-line-comment", "bom-plain-line-comment",
        )
    ] + [
        CONFIG + name for name in (
            "TestMainConfigAccepted", "TestGroupConfigAccepted", "TestChainConfigAccepted",
            "TestTestConfigAccepted", "TestRuleSetConfigAccepted", "TestDNSOverridesAccepted",
            "TestSubscriptionDNS", "TestLinuxTunUsesOwnedRoutingAndDNS",
            "TestLegacyWireGuardAcceptedByPinnedCore", "TestWireGuardPeersAndChainConfiguration",
        )
    ] + [
        SERVICE + name for name in (
            "TestLinuxSanitizeGeneratedConfig", "TestLinuxRejectsUnsafePathsAndPorts",
            "TestLinuxRuleResourceRewritesWithoutReadingSource",
            "TestLinuxInlineHostsAndProcessMatch", "TestLinuxServiceRejectsFileAndUntrustedAPI",
            "TestServiceOwnerCannotBeTakenOver", "TestLinuxRunGenerationPreventsStaleControl",
            "TestLinuxRemoteStopIdentifiesOriginalRun",
        )
    ],
    # Namespace wrappers propagate their isolated child test's nonzero exit.
    "tun": [CORE + "TestTUNNamespaceTraffic"],
    "protocol-namespace": [CORE + "TestProtocolNamespaceTraffic"],
    "process-namespace": [CORE + "TestProcessIdentityNamespaceTraffic"],
    "dns-quic": [
        CORE + name + suffix
        for name in ("TestDNSQUICTransportsLocalTraffic", "TestDNSQUICRejectsUntrustedCertificate")
        for suffix in ("", "/quic", "/h3")
    ],
}


def verify(paths, required):
    wanted = set()
    for item in required:
        package, separator, test = item.rpartition(".")
        if not separator or not package or not test.startswith("Test"):
            raise ValueError("expected required test as PACKAGE.TestName: " + item)
        wanted.add((package, test))
    actions = {}
    package_passes = set()
    errors = []
    for path in paths:
        with Path(path).open(encoding="utf-8") as stream:
            for number, line in enumerate(stream, 1):
                try:
                    item = json.loads(line)
                except json.JSONDecodeError as error:
                    raise ValueError(f"{path}:{number}: invalid go test JSON: {error.msg}") from error
                if not isinstance(item, dict):
                    raise ValueError(f"{path}:{number}: expected a go test event object")
                action, package, test = item.get("Action"), item.get("Package"), item.get("Test")
                if action == "fail":
                    errors.append(f"failed: {package}.{test}" if test else f"package failed: {package}")
                if not test:
                    if action == "pass":
                        package_passes.add(package)
                    continue
                if any(package == p and (test == t or test.startswith(t + "/")) for p, t in wanted):
                    actions.setdefault((package, test), Counter())[action] += 1
    for package, test in sorted(wanted | actions.keys()):
        observed = actions.get((package, test), Counter())
        if not observed["run"] or observed["run"] != observed["pass"] or observed["skip"] or observed["fail"]:
            errors.append(f"required test did not run and pass: {package}.{test} ({', '.join(sorted(observed)) or 'missing'})")
    for package in sorted({package for package, _ in wanted} - package_passes):
        errors.append("required package did not finish with pass: " + package)
    return errors


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    selection = parser.add_mutually_exclusive_group(required=True)
    selection.add_argument("--suite", choices=SUITES)
    selection.add_argument("--require", action="append", help="required PACKAGE.TestName; may repeat")
    parser.add_argument("results", nargs="+", help="go test -json output files")
    args = parser.parse_args()
    required = SUITES[args.suite] if args.suite else args.require
    try:
        errors = verify(args.results, required)
    except (OSError, ValueError) as error:
        errors = [str(error)]
    if errors:
        print("Ubuntu candidate test gate failed:\n" + "\n".join(errors), file=sys.stderr)
        return 1
    print(f"Ubuntu candidate test gate passed: {len(required)} required tests executed.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
