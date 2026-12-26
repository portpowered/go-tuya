# Sample products

Each file in `samples` describes one Tuya product: its category, declared
functions and one reported state. The file of the same name in `golden` holds
the capabilities `DeviceCapabilityMap` reads from that state, and the command it
builds for each capability it supports.

A golden file records what the library does now, which is not always right: a
fault it shows is fixed by a change to the library and an updated file.

After an intended change, run this from the repository root and review the
difference:

```sh
go test ./pkg/tuya -run TestProductsMatchTheirGoldenFiles -update
```

The samples come from the Tuya test fixtures of
[Home Assistant](https://github.com/home-assistant/core/tree/dev/tests/components/tuya/fixtures)
(dev branch, downloaded December 26, 2026), under the Apache License 2.0 in
`UPSTREAM-LICENSE.txt`. They were changed: names, identifiers, times and free
text are removed, and only the category, functions and state are kept. They record what a product declares and do not prove that a
physical device obeys a command.
