# "Allocation" provider for OpenTofu and Terraform

This is a provider plugin for OpenTofu and Terraform which provides a utility
for matching available values with requests for values, remembering which
have already been allocated as part of the state of a resource instance so
that there's no external storage needed.

For example, you could use this provider to allocate IP addresses from a
particular subnet prefix as a small-scale IP address numbering scheme, in
situations where a traditional remote IPAM solution would be too heavyweight:

```hcl
terraform {
  required_providers {
    memory = {
      source = "apparentlymart/alloc"
    }
  }
}

resource "alloc" "ip_addrs" {
  available = {
    for n in range(1, 256) : ".${n}" => cidrhost("192.168.0.0/24", n)
  }
  requests = [
    "foo",
    "bar",
    "baz",
  ]
}
```

For more information, refer to [the `alloc` resource type](./resources/alloc.md).
