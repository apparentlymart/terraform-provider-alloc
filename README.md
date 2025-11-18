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

The `alloc` resource type selects one element of `available` for each element
of `requests` and exports an attribute `allocated` that is a mapping from
the strings in `requests` to the allocated values from `available`.

For example, with the above configuration the `allocated` mapping _might_
contain the following (though the exact selection criteria is unspecified and
arbitrary):

```hcl
{
  "bar" = "192.168.0.12"
  "baz" = "192.168.0.52"
  "foo" = "192.168.0.129"
}
```
