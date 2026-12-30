#!/usr/bin/env bats

load 'test_helper'

teardown() {
  teardown_fixture
}

@test "a terminal that is really a pipe is an Err, and run returns it unchanged" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-tui-fixtures/no-terminal"

  run bash -c "'$ZIRRIC_BIN' run main.zirr < /dev/null"
  [ "$status" -eq 0 ]
  [[ "$output" == *"is not a terminal"* ]]
  [[ "$output" != *"Ok("* ]]
}

@test "an update that answers with something other than a Next stops the program" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-tui-fixtures/update-answers-wrong"

  run_zirric run main.zirr
  [ "$status" -ne 0 ]
  [[ "$output" == *"update answered with 42"* ]]
}
