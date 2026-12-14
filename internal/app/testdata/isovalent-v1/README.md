Synthetic policies based on the live CRD `isovalentegressgatewaypolicies.isovalent.com` inspected with `kubectl get crd`. Discovery confirmed cluster scope and served API version `isovalent.com/v1`. No policy instances were read.

The served OpenAPI schema requires `selectors`, `destinationCIDRs` and `egressGroups`. Source rules use `namespaceSelector` and `podSelector`. Optional fields include IPv4 `excludedCIDRs`, IPv4 `egressCIDRs` and `azAffinity`. Gateway groups can set `nodeSelector`, `egressIP`, `interface` and `maxGatewayNodes`.
