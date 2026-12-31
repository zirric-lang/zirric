#!/usr/bin/env bats

load 'test_helper'

teardown() {
  teardown_fixture
}

@test "test runs the stdlib runner when no task declares otherwise" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-test-fixtures/untasked"

  run_zirric test
  [ "$status" -eq 0 ]
  [[ "$output" == *"TAP version"* ]]
  [[ "$output" == *"untasked.thing._t.testAdd"* ]]
  [[ "$output" == *"PASSED"* ]]
}

@test "test reaches the declarations of the package's own root module" {
  # The generated runner used to be registered as the root module itself, which shadowed the real one:
  # a package keeping its declarations at its root saw them vanish from its own tests.
  setup_fixture "$BATS_TEST_DIRNAME/zirric-test-fixtures/rootmodule"

  run_zirric test
  [ "$status" -eq 0 ]
  [[ "$output" == *"rootmodule._t.testGreet"* ]]
  [[ "$output" == *"PASSED"* ]]
}

@test "test exits non-zero when a test fails" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-test-fixtures/failing"

  run_zirric test
  [ "$status" -ne 0 ]
  [[ "$output" == *"FAILED"* ]]
}

@test "test runs a declared test task instead" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-test-fixtures/tasked"

  run_zirric test
  [ "$status" -eq 0 ]
  [[ "$output" == *"the task ran"* ]]
  [[ "$output" != *"TAP version"* ]]
}

@test "test reports a test module that does not parse instead of finding no tests in it" {
  # A module the resolver could not read used to be dropped without a word, so a test module that stopped
  # compiling looked like one holding no tests, and the run still passed.
  setup_fixture "$BATS_TEST_DIRNAME/zirric-test-fixtures/unparsable"

  run_zirric test
  [ "$status" -ne 0 ]
  [[ "$output" == *"unparsable.thing._t"* ]]
  [[ "$output" == *"does not compile"* ]]
}

@test "test fails a test that errors at runtime by name, and runs the others" {
  # A runtime error in a test used to end the whole run, so every test after it went unreported.
  setup_fixture "$BATS_TEST_DIRNAME/zirric-test-fixtures/crashing"

  run_zirric test
  [ "$status" -ne 0 ]
  [[ "$output" == *"not ok 1 - crashing.thing._t.testACrashes"* ]]
  [[ "$output" == *"crashing.thing._t.testACrashes failed with an error:"* ]]
  [[ "$output" == *"ok 2 crashing.thing._t.testBPasses"* ]]
  [[ "$output" == *"not ok 3 - crashing.thing._t.testCCrashesDeepInsideALoop"* ]]
  [[ "$output" == *"ok 4 crashing.thing._t.testDPassesAfterwards"* ]]
  [[ "$output" == *"# 2	2	0	0"* ]]
}

@test "test fails a test that returns no Result by name, and runs the others" {
  # The runner used to stop at such a test with an error inside itself, naming neither the test nor the rest.
  setup_fixture "$BATS_TEST_DIRNAME/zirric-test-fixtures/noresult"

  run_zirric test
  [ "$status" -ne 0 ]
  [[ "$output" == *"noresult.thing._t.testDiscardsTheAssert did not return a Result, got void"* ]]
  [[ "$output" == *"ok 2 noresult.thing._t.testPasses"* ]]
}
