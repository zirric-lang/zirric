#!/usr/bin/env bats

load 'test_helper'

teardown() {
  teardown_fixture
}

@test "a .zirr file is run by naming it" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-run-fixtures/script"

  run_zirric main.zirr
  [ "$status" -eq 0 ]
  [[ "$output" == *"main.zirr"* ]]
}

@test "arguments after the file reach the program" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-run-fixtures/script"

  run_zirric main.zirr a b
  [ "$status" -eq 0 ]
  [[ "$output" == *"a"* ]]
  [[ "$output" == *"b"* ]]
}

@test "run still takes a file explicitly" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-run-fixtures/script"

  run_zirric run main.zirr
  [ "$status" -eq 0 ]
  [[ "$output" == *"main.zirr"* ]]
}

@test "naming a file that does not exist reports the file, not an unknown command" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-run-fixtures/script"

  run_zirric nope.zirr
  [ "$status" -ne 0 ]
  [[ "$output" != *"unknown command"* ]]
}

@test "a name that is neither a command nor a .zirr file is still an unknown command" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-run-fixtures/script"

  run_zirric nonsense
  [ "$status" -ne 0 ]
  [[ "$output" == *"unknown command"* ]]
}

@test "a directory is run as a module by naming it" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-run-fixtures/script"
  mkdir -p sub
  printf 'mod runscript.sub\n\nimport fmt\nimport os\n\nfmt.fprintln(os.stdout(), "the sub module ran")\n' > sub/m.zirr

  run_zirric sub
  [ "$status" -eq 0 ]
  [[ "$output" == *"the sub module ran"* ]]
}

@test "a task wins over a directory of the same name" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-run-fixtures/script"
  mkdir -p sub
  printf 'mod runscript.sub\n\nimport fmt\nimport os\n\nfmt.fprintln(os.stdout(), "the sub module ran")\n' > sub/m.zirr
  cat >> Cavefile <<'ZF'

import tasks

@tasks.Name("sub")
@tasks.Exec("main.zirr")
data SubTask {}
ZF

  run_zirric sub
  [ "$status" -eq 0 ]
  [[ "$output" != *"the sub module ran"* ]]
}

@test "a file named by an absolute path runs in its own project, wherever zirric runs" {
  # The absolute path used to be joined onto the working directory, naming a file that does not exist.
  setup_fixture "$BATS_TEST_DIRNAME/zirric-run-fixtures/package"

  cd /
  run_zirric run "$TEST_PROJECT_DIR/main.zirr"
  [ "$status" -eq 0 ]
  [[ "$output" == *"hi from lib"* ]]

  cd "$TEST_PROJECT_DIR/lib"
  run_zirric run "$TEST_PROJECT_DIR/main.zirr"
  [ "$status" -eq 0 ]
  [[ "$output" == *"hi from lib"* ]]
}

@test "a file in a subfolder of its project runs in that project" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-run-fixtures/package"

  cd lib
  run_zirric run ../main.zirr
  [ "$status" -eq 0 ]
  [[ "$output" == *"hi from lib"* ]]
}

@test "a program in a package runs with the other files of its module" {
  # The program used to be compiled alone under its module's name, so its siblings vanished from it and from every import of that module.
  setup_fixture "$BATS_TEST_DIRNAME/zirric-run-fixtures/rootsiblings"

  run_zirric run main.zirr
  [ "$status" -eq 0 ]
  [[ "$output" == *"hello"* ]]
  [[ "$output" == *"HELLO"* ]]
}

@test "a loose script runs alone, without the scripts beside it" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-run-fixtures/loosescripts"

  run_zirric run a.zirr
  [ "$status" -eq 0 ]
  [[ "$output" == *"from a"* ]]
  [[ "$output" != *"from b"* ]]
}

@test "a program declaring another module than its directory's is reported as such" {
  setup_fixture "$BATS_TEST_DIRNAME/zirric-run-fixtures/wrongmod"

  run_zirric run main.zirr
  [ "$status" -ne 0 ]
  [[ "$output" == *"conflicting module declaration"* ]]
  [[ "$output" != *"does not declare"* ]]
}
