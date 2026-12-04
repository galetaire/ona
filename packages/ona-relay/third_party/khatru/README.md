# khatru v0.19.1, patched

A copy of [khatru](https://github.com/fiatjaf/khatru) v0.19.1 (public
domain, see `LICENSE`): its root package and `policies`, the parts Ona's
relay uses. `go.mod` in `packages/ona-relay` points here.

One change, in `listener.go`: `notifyListeners` copies the list of
subscriptions under `clientsMutex` before sending an event to them. In
v0.19.1 it read the list unlocked while `removeListenerId` (a client closing
a subscription) swapped entries in it, a data race the race detector found
when a phone's inbox kept one connection open.

Ona's own rules check every receiver again (`PreventBroadcast`), so even
then no one got mail they weren't allowed to read. When a khatru release
fixes it, remove this folder and the `replace` line.
