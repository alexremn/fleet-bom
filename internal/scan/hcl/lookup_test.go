// SPDX-License-Identifier: Apache-2.0

package hcl_test

import "testing"

const functionsTable = `locals {
  fns = {
    api  = { runtime = "python3.8", handler = "index.handler", image = "acme/api:1.2" }
    cron = { handler = "cron.handler" }
  }
  open = merge({ api = { handler = "x" } }, var.more)
}
`

func TestLookupInAnElementOfALoopReportsWhatIsWrittenInTheMap(t *testing.T) {
	for _, expr := range []string{
		`lookup(each.value, "runtime", "python3.12")`,
		`coalesce(lookup(each.value, "runtime", null), "python3.12")`,
		`try(lookup(each.value, "runtime"), "python3.12")`,
		`lookup(lookup(local.fns, each.key, {}), "runtime", "python3.12")`,
		`lookup(local.fns[each.key], "runtime", "python3.12")`,
	} {
		f := files{"main.tf": functionsTable + "resource \"aws_lambda_function\" \"a\" {\n  for_each = local.fns\n  runtime  = " + expr + "\n}"}
		wantComponents(t, f, "main.tf:3 image api 1.2", "main.tf:10 runtime python 3.12?", "main.tf:10 runtime python 3.8?")
		wantWarnings(t, f)
	}
}

func TestLookupReportsOnlyTheMemberWithTheKey(t *testing.T) {
	f := files{"main.tf": functionsTable + `module "a" {
  source   = "./fn"
  for_each = local.fns
  image    = lookup(each.value, "image", "acme/default:1.0")
}
resource "aws_lambda_function" "b" {
  runtime = lookup(local.fns.api, "runtime", "nodejs26.x")
}`}
	wantComponents(t, f, "main.tf:3 image api 1.2", "main.tf:11 image default 1.0?",
		"main.tf:14 runtime node 26?", "main.tf:14 runtime python 3.8?")
	wantWarnings(t, f)
}

func TestLookupWithoutAMatchReportsTheDefaultOnly(t *testing.T) {
	f := files{"main.tf": functionsTable + "resource \"aws_lambda_function\" \"a\" {\n  runtime = lookup(local.fns.cron, \"runtime\", \"nodejs26.x\")\n}"}
	wantComponents(t, f, "main.tf:9 runtime node 26?")
	wantWarnings(t, f)
}

func TestLookupInAMapThatIsNotKnownIsANoteNextToTheDefault(t *testing.T) {
	for _, from := range []string{"each.value", "var.unknown", "local.open", "module.x.fns"} {
		f := files{"main.tf": functionsTable + "resource \"aws_lambda_function\" \"a\" {\n  runtime = lookup(" + from + ", \"runtime\", \"nodejs26.x\")\n}"}
		wantComponents(t, f, "main.tf:9 runtime node 26?")
		wantWarnings(t, f, "unresolved main.tf:9 ~ lookup() is not evaluated")
	}
}
