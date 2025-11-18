# `alloc` resource type

The `alloc` resource type allocates values from a fixed pool to an arbitrary
set of request keys.

For example, the following allocates IP addresses from a fixed set, associating
one with each of the keys in `requests`:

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

The provider selects one element of `available` for each element of `requests`
and exports an attribute `allocated` that is a mapping from the strings in
`requests` to the allocated values from `available`.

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

If you change the elements in `requests` on subsequent plan/apply rounds, the
provider will add or remove elements of `allocated` as appropriate, while
preserving the allocations for any element of `requests` that already has
an element in `allocated`.

This is intended for handling ad-hoc allocations of a small, fixed set of
objects that are all fungible such that it doesn't matter which one gets
chosen as the value for a particular requester.

## Allocation Rules

The `available` argument is a map of values of an arbitrary type, but all
elements must be of the same type. The above example included a map
of strings representing IP addresses, but you might instead choose to use
a set of objects that all have the same attributes. In particular, it's valid
to assign the entirety of a resource that uses `for_each` to declare multiple
instances as long as all of the resource type's attributes are statically-typed.

The keys of `available` *must* be known during the planning phase so that the
provider can know how many allocations are available, but the values are
allowed to be unknown or contain unknown values. The keys are arbitrary and
used only as tracking keys so that the associated values can potentially change
in-place over time without disturbing existing allocations.

The `requests` argument is a set of string keys, each of which will be allocated
one of the values from `available`. The provider returns an error if there are
not enough unused elements of `available` to satisfy all of the elements of
`requests`. Therefore there must be at least as many elements of `available`
as there are of `requests` in any valid configuration. The `requests` set
must be known during the planning phase so that the provider can predict how
many allocations are needed.

If you remove an element from `available` that had previously been allocated
to an element of `requests` and that element of `requests` is still present
then the provider will attempt to allocate a different element from `available`
to use for it instead. If you remove an element from `requests` then its
allocation will be released and the associated value might be used for another
new request added at the same time.

The provider will attempt to avoid reusing reassigning a value from `available`
for a new request in the same round as deallocating that value from another
request if possible, but will reassign a value to a new request in-place if
there are not enough previously-unused values available.

## Limits of Scale

The `alloc` resource type is intended only for matching a small set of requests
with a small set of values. There is no explicit limit, but thousands of elements
in `available` is likely to cause poor performance and will bloat the size of
OpenTofu or Terraform state snapshots.

If you need to allocate from a pool of thousands of objects or more, prefer to
use a remote system with its own dedicated storage for allocations instead.
For allocating IP addresses at a large scale, use IPAM software.
