![Laravel Go CCPA Breaches](banners/laravel-go-ccpa-breaches.png)

# Laravel Go CCPA Breaches

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-ccpa-breaches?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-ccpa-breaches/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-ccpa-breaches/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-ccpa-breaches/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-ccpa-breaches?style=flat-square)](LICENSE.md)

California data breach notices (Cal. Civ. Code §1798.82) for [Laravel for Go](https://go.laravel.com): register a breach of the security of the system, assess whether residents must be told, notify them "in the most expedient time possible" by a target you set (California fixes no number of days), hold the notice while law enforcement asks (§1798.82(c)), send the Attorney General a sample above 500 residents (§1798.82(f)), build the notice in the statutory format (§1798.82(d)(1)) and list what's overdue (`ccpa:breaches-overdue`).

Go port of [jeffersongoncalves/laravel-ccpa-breaches](https://github.com/jeffersongoncalves/laravel-ccpa-breaches).

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-ccpa-breaches
```

```go
import "github.com/jeffersongoncalves/laravel-go-ccpa-breaches"

laravel.Options{
	Packages: []laravel.Package{ccpabreaches.New()}, // ccpa_breaches migration + ccpa:breaches-overdue
}
```

| Env | Default | |
|---|---|---|
| `CCPA_BREACHES_TARGET_DAYS` | `30` | Your own target for the resident notice; `0` turns it and the overdue alerts off |
| `CCPA_BREACHES_ATTORNEY_GENERAL_THRESHOLD` | `500` | More residents than this owe the Attorney General a sample (§1798.82(f)) |

## Usage

```go
br := ccpabreaches.From(r)

laptop, err := br.Open(r, "Stolen laptop", nil, ccpabreaches.Details{  // discovered now
	WhatHappened:   "A laptop was stolen.",
	DataCategories: []string{"name", "Social Security number"},
})
br.DelayForLawEnforcement(r, &laptop, "Police investigation")  // no overdue alert
br.Assess(r, &laptop, true, "Unencrypted SSNs")
br.NotifyResidents(r, &laptop, nil, false)                     // true = substitute notice
br.NotifyAttorneyGeneral(r, &laptop, "AG-1", nil)
br.Close(r, &laptop)                                           // assessed, no notice owed

laptop.OwesResidentNotice(); laptop.IsOverdue(); br.OwesAttorneyGeneralNotice(laptop)
br.Pending(r)                                                  // still owing a notice
ccpabreaches.Overdue(r)                                        // past your target
ccpabreaches.Notice(laptop, "privacy@example.com")             // the §1798.82(d)(1) headings, in order
```

```bash
your-app ccpa:breaches-overdue
```

Every function returns an `error` (close before assessing or while a notice is owed, query errors). Differences from the PHP package: no events or facade (check `Overdue` from your own schedule), and the target is turned off with `0` instead of an empty value.

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
