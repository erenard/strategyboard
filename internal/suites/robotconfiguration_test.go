// The robot configuration suite: test/RobotConfigurationTest.java, models.openttd.RobotConfiguration -
// the enum tying a scenario row to the admin port the robot connects to.
//
// Java is an enum of five constants, each a singleton carrying a final adminPort and scenarioId, so
// fromScenarioId() answers the very same instance and the callers compare with ==. Go is a slice of five
// values built from config.AdminPortBase (migration plan, Phase 5 step 5), which is the one deviation the
// suite pins:
//
//   - Configurations() builds fresh structs on every call, so a caller compares the fields, not the
//     instance. ConfigurationForScenario() answers a pointer to a copy of the entry, and the test below
//     asserts value equality.
//   - The constants have names (ARTIC, DESERTIC, HIGH_SPEED, STEAM, TOYLAND) and ordinals in Go only as
//     positions of the slice; the order is what Openttd.index() walks to build its five status boxes, so it
//     is asserted through the port-and-id pairs.
//   - Only the scenario ids are fixed. The ports move with the base, so the assertions below run against the
//     production base 3977 and then against a moved base, restoring it afterwards: every other suite reads
//     the default.
package suites_test

import (
	"strconv"
	"strings"
	"testing"

	"strategyboard/internal/robot"
)

// configurationLines is Arrays.toString(RobotConfiguration.values()) in the Go shape: "port:scenarioId"
// per entry, in the order the enum declares its constants.
func configurationLines(entries []robot.RobotConfiguration) string {
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, strconv.Itoa(entry.AdminPort)+":"+strconv.FormatInt(entry.ScenarioID, 10))
	}
	return "[" + strings.Join(out, ", ") + "]"
}

func TestTheFiveConstantsCarryTheirPortAndTheirScenarioId(t *testing.T) {
	entries := robot.Configurations()
	assertCount(t, len(entries), 5)
	assertText(t, configurationLines(entries), "[3977:3, 4077:4, 4177:1, 4277:5, 4377:2]")

	// The same five pairs by position, which is the order Java's enum declares ARTIC..TOYLAND.
	assertCount(t, entries[0].AdminPort, 3977)
	assertCount(t, entries[0].ScenarioID, int64(3))
	assertCount(t, entries[1].AdminPort, 4077)
	assertCount(t, entries[1].ScenarioID, int64(4))
	assertCount(t, entries[2].AdminPort, 4177)
	assertCount(t, entries[2].ScenarioID, int64(1))
	assertCount(t, entries[3].AdminPort, 4277)
	assertCount(t, entries[3].ScenarioID, int64(5))
	assertCount(t, entries[4].AdminPort, 4377)
	assertCount(t, entries[4].ScenarioID, int64(2))
}

func TestValuesAreListedInTheOrderTheEnumDeclaresThem(t *testing.T) {
	first := robot.Configurations()[0]
	assertCount(t, first.AdminPort, 3977)
	assertCount(t, first.ScenarioID, int64(3))

	// The order is stable across calls, so the five status boxes of openttd/Openttd/index.html keep their
	// rows: Artic, Desertic, High Speed, Steam, Toyland.
	again := robot.Configurations()
	assertText(t, configurationLines(again), configurationLines(robot.Configurations()))
	assertText(t, configurationLines(again), "[3977:3, 4077:4, 4177:1, 4277:5, 4377:2]")
}

func TestFromScenarioIdResolvesEveryScenarioOfTheLeaderboard(t *testing.T) {
	for scenarioID, adminPort := range map[int64]int{1: 4177, 2: 4377, 3: 3977, 4: 4077, 5: 4277} {
		entry := robot.ConfigurationForScenario(scenarioID)
		if entry == nil {
			t.Fatalf("scenario %d must resolve", scenarioID)
		}
		assertCount(t, entry.AdminPort, adminPort)
		assertCount(t, entry.ScenarioID, scenarioID)
	}
}

func TestFromScenarioIdAnswersNothingForAnyOtherValue(t *testing.T) {
	// 6 is the id of a scenario the fixtures never insert; 0 is what a missing id binds to.
	for _, scenarioID := range []int64{6, 0, -1, 1000} {
		if entry := robot.ConfigurationForScenario(scenarioID); entry != nil {
			t.Fatalf("scenario %d must answer nothing: %+v", scenarioID, *entry)
		}
	}

	// An admin port is not a scenario id: 4377 belongs to Toyland as its port, and finds nothing.
	if entry := robot.ConfigurationForScenario(4377); entry != nil {
		t.Fatalf("4377 is a port, not a scenario id: %+v", *entry)
	}
	if entry := robot.ConfigurationForScenario(3977); entry != nil {
		t.Fatalf("3977 is a port, not a scenario id: %+v", *entry)
	}
}

func TestTheScenarioIdsAndThePortsNeverCollide(t *testing.T) {
	entries := robot.Configurations()
	for left := range entries {
		for right := range entries {
			if left == right {
				continue
			}
			assertText(t, flagText(entries[left].ScenarioID != entries[right].ScenarioID), "true")
			assertText(t, flagText(entries[left].AdminPort != entries[right].AdminPort), "true")
			// No port is a scenario id either, so a confused caller cannot hit the wrong entry.
			assertText(t, flagText(int64(entries[left].AdminPort) != entries[right].ScenarioID), "true")
		}
	}
}

func TestTheLookupAnswersACopyOfTheEntryItHolds(t *testing.T) {
	// Java's enum constants are singletons, so fromScenarioId(1L) == HIGH_SPEED. Go builds the entries on
	// every call, so equality is by value: two lookups of the same scenario answer the same pair, and the
	// callers (openttd.Openttd.index(), the robot supervisor) read the fields rather than comparing pointers.
	first := robot.ConfigurationForScenario(1)
	second := robot.ConfigurationForScenario(1)
	if first == nil || second == nil {
		t.Fatal("scenario 1 must resolve")
	}
	assertText(t, flagText(*first == *second), "true")
	assertText(t, flagText(first == second), "false")
	assertText(t, flagText(*first == robot.Configurations()[2]), "true")
}

func TestThePortsMoveWithTheBaseOfTheConfiguration(t *testing.T) {
	// Staging runs its own gameservers beside Play's and must never open a port Play's robot holds, so the
	// base moves every entry by the same amount. Restore the production base for the suites that follow.
	defer robot.SetAdminPortBase(3977)

	robot.SetAdminPortBase(4977)
	assertText(t, configurationLines(robot.Configurations()), "[4977:3, 5077:4, 5177:1, 5277:5, 5377:2]")
	assertCount(t, robot.ConfigurationForScenario(1).AdminPort, 5177)

	// A non-positive base is ignored, so a missing or broken key cannot open port 0.
	robot.SetAdminPortBase(0)
	assertText(t, configurationLines(robot.Configurations()), "[4977:3, 5077:4, 5177:1, 5277:5, 5377:2]")
	robot.SetAdminPortBase(-1)
	assertText(t, configurationLines(robot.Configurations()), "[4977:3, 5077:4, 5177:1, 5277:5, 5377:2]")
}
