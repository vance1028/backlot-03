// Package seed loads the demo data set of the film base so the HTTP API and the
// CLI are usable without an external database.
//
// The sample picture is a Middle East set drama that gave up shooting abroad and
// had its town built on the lot instead: a practical set of more than one
// hundred thousand square metres with two hundred odd structures.
package seed

import (
	"fmt"

	"backlot/internal/construction"
	"backlot/internal/model"
	"backlot/internal/store"
)

// ProductionID is the identifier of the demo picture.
const ProductionID = "P-DRAGON"

// ZoneMiddleEast is the identifier of the Middle East practical set.
const ZoneMiddleEast = "Z-MIDEAST"

// Productions returns the demo pictures.
func Productions() []model.Production {
	return []model.Production{
		{
			ID:          ProductionID,
			Title:       "欢迎来龙餐馆",
			Studio:      "青岛东方影都",
			PreviewDate: "2026-07-31",
			ReleaseDate: "2026-08-01",
			Genre:       "剧情",
		},
		{
			ID:          "P-HARBOR",
			Title:       "港湾来信",
			Studio:      "青岛东方影都",
			ReleaseDate: "2026-10-01",
			Genre:       "文艺",
		},
	}
}

// Zones returns the demo zones of the film base.
func Zones() []model.Zone {
	return []model.Zone{
		{
			ID:                ZoneMiddleEast,
			Name:              "中东街区实景",
			ProductionID:      ProductionID,
			PlannedAreaSqm:    103_000,
			PlannedStructures: 212,
			Style:             "middle-east-town",
			Note:              "因海外战事放弃境外拍摄，全部在基地内搭建",
		},
		{
			ID:                "Z-OLDPORT",
			Name:              "老码头街区",
			ProductionID:      "P-HARBOR",
			PlannedAreaSqm:    24_000,
			PlannedStructures: 48,
			Style:             "harbor-1930s",
		},
		{
			ID:                "Z-DESERT",
			Name:              "戈壁外景地",
			ProductionID:      ProductionID,
			PlannedAreaSqm:    18_000,
			PlannedStructures: 12,
			Style:             "desert",
		},
	}
}

// Stages returns the demo sound stages.
func Stages() []model.Stage {
	return []model.Stage{
		{ID: "S-01", Name: "1 号摄影棚", AreaSqm: 5_000, OpenHour: 8, ShutHour: 22},
		{ID: "S-02", Name: "2 号摄影棚", AreaSqm: 3_200, OpenHour: 8, ShutHour: 20},
		{ID: "S-03", Name: "水下摄影棚", AreaSqm: 2_000, OpenHour: 9, ShutHour: 18},
	}
}

// structureSpec describes one demo structure.
type structureSpec struct {
	zoneID  string
	name    string
	kind    string
	areaSqm int
	floors  int
	// status is the construction state the structure ends up in.
	status model.BuildStatus
	// inspection is applied when the structure reaches the inspected state.
	inspection *construction.InspectRequest
}

// structureSpecs returns the demo structures.
func structureSpecs() []structureSpec {
	passed := func() *construction.InspectRequest {
		return &construction.InspectRequest{Inspector: "张工", Passed: true}
	}
	failed := func(findings ...string) *construction.InspectRequest {
		return &construction.InspectRequest{Inspector: "张工", Passed: false, Findings: findings}
	}
	return []structureSpec{
		{ZoneMiddleEast, "主街商铺 A 排", "shopfront", 6_400, 2, model.StatusInspected, passed()},
		{ZoneMiddleEast, "龙餐馆主楼", "restaurant", 3_800, 3, model.StatusInspected, passed()},
		{ZoneMiddleEast, "清真寺穹顶", "landmark", 5_200, 1, model.StatusInspected, passed()},
		{ZoneMiddleEast, "老城门与城墙", "gate", 7_600, 2, model.StatusInspected, passed()},
		{ZoneMiddleEast, "香料市集棚架", "market", 4_100, 1, model.StatusInspected, failed("棚架承重需复核")},
		{ZoneMiddleEast, "临街民居 B 组", "residence", 5_900, 2, model.StatusBuilding, nil},
		{ZoneMiddleEast, "汽修厂与后巷", "workshop", 3_300, 1, model.StatusBuilding, nil},
		{ZoneMiddleEast, "水塔与配电房", "utility", 1_200, 1, model.StatusPlanned, nil},
		{"Z-OLDPORT", "码头货栈", "warehouse", 2_600, 2, model.StatusInspected, passed()},
		{"Z-OLDPORT", "海关钟楼", "landmark", 1_400, 3, model.StatusBuilding, nil},
		{"Z-DESERT", "商队营地", "camp", 2_200, 1, model.StatusInspected, passed()},
		{"Z-DESERT", "废弃加油站", "station", 900, 1, model.StatusPlanned, nil},
	}
}

// BoxOffice returns the daily box office of the demo picture, in yuan.
//
// The run crosses one hundred million on the third day, lands exactly on three
// hundred million on the sixth and exactly on five hundred million on the last.
func BoxOffice() []model.BoxOfficeEntry {
	return []model.BoxOfficeEntry{
		{ProductionID: ProductionID, Date: "2026-07-31", Kind: model.ReleasePreview, Gross: 12_000_000, Admissions: 280_000, Screenings: 9_800},
		{ProductionID: ProductionID, Date: "2026-08-01", Kind: model.ReleaseRegular, Gross: 48_000_000, Admissions: 1_150_000, Screenings: 62_000},
		{ProductionID: ProductionID, Date: "2026-08-02", Kind: model.ReleaseRegular, Gross: 100_000_000, Admissions: 2_400_000, Screenings: 78_000},
		{ProductionID: ProductionID, Date: "2026-08-03", Kind: model.ReleaseRegular, Gross: 60_000_000, Admissions: 1_430_000, Screenings: 71_000},
		{ProductionID: ProductionID, Date: "2026-08-04", Kind: model.ReleaseRegular, Gross: 50_000_000, Admissions: 1_190_000, Screenings: 69_000},
		{ProductionID: ProductionID, Date: "2026-08-05", Kind: model.ReleaseRegular, Gross: 30_000_000, Admissions: 720_000, Screenings: 66_000},
		{ProductionID: ProductionID, Date: "2026-08-06", Kind: model.ReleaseRegular, Gross: 45_000_000, Admissions: 1_070_000, Screenings: 67_000},
		{ProductionID: ProductionID, Date: "2026-08-07", Kind: model.ReleaseRegular, Gross: 75_000_000, Admissions: 1_780_000, Screenings: 74_000},
		{ProductionID: ProductionID, Date: "2026-08-08", Kind: model.ReleaseRegular, Gross: 80_000_000, Admissions: 1_900_000, Screenings: 76_000},
	}
}

// Load writes the demo reference data into the store.
func Load(st *store.Store) error {
	for _, production := range Productions() {
		if err := st.PutProduction(production); err != nil {
			return fmt.Errorf("seed production %s: %w", production.ID, err)
		}
	}
	for _, zone := range Zones() {
		if err := st.PutZone(zone); err != nil {
			return fmt.Errorf("seed zone %s: %w", zone.ID, err)
		}
	}
	for _, stage := range Stages() {
		if err := st.PutStage(stage); err != nil {
			return fmt.Errorf("seed stage %s: %w", stage.ID, err)
		}
	}
	for _, entry := range BoxOffice() {
		if err := st.AppendBoxOffice(entry); err != nil {
			return fmt.Errorf("seed box office %s: %w", entry.Date, err)
		}
	}
	return nil
}

// Structures registers the demo structures through the construction service so
// the acceptance records look exactly like real inspections.
func Structures(con *construction.Service) ([]*model.SetStructure, error) {
	built := make([]*model.SetStructure, 0)
	for _, spec := range structureSpecs() {
		structure, err := con.Add(construction.AddRequest{
			ZoneID:  spec.zoneID,
			Name:    spec.name,
			Kind:    spec.kind,
			AreaSqm: spec.areaSqm,
			Floors:  spec.floors,
		})
		if err != nil {
			return nil, fmt.Errorf("seed structure %q: %w", spec.name, err)
		}
		if spec.status == model.StatusPlanned {
			built = append(built, structure)
			continue
		}
		if structure, err = con.Advance(structure.ID, model.StatusBuilding); err != nil {
			return nil, fmt.Errorf("seed structure %q: %w", spec.name, err)
		}
		if spec.inspection != nil {
			if structure, err = con.Inspect(structure.ID, *spec.inspection); err != nil {
				return nil, fmt.Errorf("seed inspection %q: %w", spec.name, err)
			}
		}
		built = append(built, structure)
	}
	return built, nil
}

// ShootDays registers the demo call sheets.
//
// The first day only uses structures that passed acceptance; the second one also
// lists a scene on a set that is still being built.
func ShootDays(st *store.Store, structures []*model.SetStructure) error {
	byName := map[string]*model.SetStructure{}
	for _, structure := range structures {
		byName[structure.Name] = structure
	}
	pick := func(name string) (string, error) {
		structure, ok := byName[name]
		if !ok {
			return "", fmt.Errorf("seed shoot day: structure %q is missing: %w", name, errIntegrity)
		}
		return structure.ID, nil
	}

	mainStreet, err := pick("主街商铺 A 排")
	if err != nil {
		return err
	}
	restaurant, err := pick("龙餐馆主楼")
	if err != nil {
		return err
	}
	gate, err := pick("老城门与城墙")
	if err != nil {
		return err
	}
	residence, err := pick("临街民居 B 组")
	if err != nil {
		return err
	}

	days := []*model.ShootDay{
		{
			ID:           "SD-0001",
			ProductionID: ProductionID,
			Date:         "2026-03-02",
			ZoneID:       ZoneMiddleEast,
			Unit:         "A 组",
			Scenes: []model.Scene{
				{Number: "12", StructureID: mainStreet, Synopsis: "主街追车", Pages: 3},
				{Number: "13", StructureID: restaurant, Synopsis: "餐馆开门", Pages: 2},
				{Number: "14", StructureID: gate, Synopsis: "城门夜戏", Pages: 4},
			},
		},
		{
			ID:           "SD-0002",
			ProductionID: ProductionID,
			Date:         "2026-03-03",
			ZoneID:       ZoneMiddleEast,
			Unit:         "B 组",
			Scenes: []model.Scene{
				{Number: "21", StructureID: restaurant, Synopsis: "厨房长镜", Pages: 5},
				{Number: "22", StructureID: residence, Synopsis: "民居对话", Pages: 2},
			},
		},
	}
	for _, day := range days {
		if err := st.PutShootDay(day); err != nil {
			return fmt.Errorf("seed shoot day %s: %w", day.ID, err)
		}
	}
	return nil
}

// errIntegrity marks an inconsistent demo data set.
var errIntegrity = fmt.Errorf("demo data set is inconsistent")
