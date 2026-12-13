# daal-fieldtest-v1 golden vectors

Written once by `DAAL_FIELDTEST_GOLDEN=write go test ./fieldtestreport/ -run TestGolden`
(bundle/go); checked by `TestGolden` on every run. For the deploy helper's
`report-open` and the wizard's inbox and viewer tests (specs/field-test-v1.md §11.2).

| file | what |
|---|---|
| `report-key.hex` | a TEST field-test report key (64 hex, the X25519 private scalar, as `report-open` reads it on stdin). Never a real key. |
| `report-address.txt` | its `daal1…` address |
| `full.json` | a full `person` bundle (every section, diagnostics, the v2 probe), canonical JSON |
| `full.sealed` | `full.json` framed (0x00DFT, gzip, 4 KiB zero padding) and sealed (`DSBR 0x00 0x01` ‖ age) |
| `short.json` | the short bundle (armor form) |
| `short.sealed` | `short.json` sealed with 1 KiB padding |
| `short.armor.txt` | `short.sealed` as armored text (2 chunks) |
