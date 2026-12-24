# Withings device readings

What each Withings device records and how the API exposes it. Machine-readable twin: `internal/withingsapi/data/devices.json` (27 devices, 331 readings, 5 of them marked unverified). Companion to `docs/API-ENDPOINTS.md` (measure types, position codes, `data_fields`, model table).

Retrieved 2026-12-02; the device table was compared again on 2026-12-24 and had not changed. Nothing here was checked against a live account: every row comes from Withings' published pages. Anything those pages do not state is marked **UNVERIFIED**.

## Sources

| Short name | URL | What it gave |
|---|---|---|
| Device table | <https://developer.withings.com/developer-guide/v3/data-api/all-available-health-data/> | Which device records which biomarker, the plan, the region, and (in the page's JS data, shown on hover) the meastype or data field and the webservice. All rows below come from here unless noted. |
| Body Scan guide | <https://developer.withings.com/developer-guide/v3/data-api/all-available-health-data-body-scan> | The only device-specific guide page on the developer site. Adds types 158, 159, 229 and the five segment names. |
| OpenAPI spec | <https://developer.withings.com/openapi.yaml> (rendered at <https://developer.withings.com/api-reference>) | meastype list, `attrib`, `position`, `model` / `model_id` tables, `confirmuser`. Byte-identical to `internal/withingsapi/testdata/withings-openapi.yaml` on 2026-12-02. |
| Plans | <https://static.withings.com/content/api/plans/plans.html> | Plan names: Start for Free, Enterprise, Advanced Biomarkers. |
| Program Member ID guide | <https://developer.withings.com/developer-guide/v3/integration-guide/program-member-id/program-member-id-confirm-a-measure> and sibling pages | The only prose on `confirmuser`. |
| Support: scale comparison | <https://support.withings.com/hc/en-us/articles/48036499803921-Scales-Comparing-Metrics-and-Features> | Hardware codes (WBS16 = BodyFit), consumer feature lists. |
| Support: BodyFit FAQ | <https://support.withings.com/hc/en-us/articles/45163303853329-BodyFit-Frequently-asked-questions-FAQ> | "6 body zones (arms, legs, torso, abdomen)", Metabolic Age. |
| Support: BodyFit PWV | <https://support.withings.com/hc/en-us/articles/45133943852305-BodyFit-Vascular-Age-and-Pulse-Wave-Velocity> | PWV only on BodyFit scales bought in Europe. |
| BodyFit press release | <https://media-cdn.withings.com/press/press-releases/body-fit/CP-Withings-Bodyfit-US.pdf> | Launch 2026-06-02, 6-zone analysis, 8 electrodes, 13 frequencies. |

The withings.com product pages return HTTP 403 to non-browser clients and were not read.

## Which command returns a reading

| API source in the tables | Decoded command |
|---|---|
| `getmeas` type N | `wcli measures` (every type), `wcli weighins` / `wcli body` / `wcli weight` (scales), `wcli bp` (blood pressure) |
| `measure getactivity` | `wcli activity` |
| `measure getintradayactivity` | `wcli intraday` |
| `measure getworkouts` | `wcli workouts` |
| `sleep getsummary` | `wcli nights` |
| `sleep get` | `wcli sleep-stages` |
| `heart list`, `heart get` | `wcli ecg`, `wcli ecg-signal` |
| `stetho list`, `stetho get` | `wcli stethoscope`, `wcli stethoscope-signal` |
| `answers get` | none: partner survey answers, raw `wcli answers get` only |

`TestEveryDocumentedDeviceReadingIsReachableAndNamedThroughADecodedCommand` reads `devices.json` and fails unless every reading below is reachable through its command and comes back named. Readings marked unverified here, devices without a documented model id, and the one reading without a decoded command are listed in that test with the reason. Types 158 and 159 decode as `nerve_health_score_left_foot` and `nerve_health_score_right_foot`.

## How to read the tables

- **API source**: `getmeas` type N is `measure getmeas` with `meastype=N`; otherwise endpoint and field (`data_fields` name, or response path such as `ecg.signalid`).
- **Plan**: "core" is what the device table calls standard (available on every plan); "Advanced Biomarkers" needs that plan. The plans page has three tiers (Start for Free, Enterprise, Advanced Biomarkers); the first two carry the same data.
- **Region**: where the device must have been purchased, as flagged in the device table. `all` means no flag.
- The device table has 27 device columns or names once "Body +" and "Body Cardio" are included (they appear in the page data but not as rendered columns). "All Watches" is Withings' own generic column.
- Multi-field rows of the Withings table are split into one row per field here, so that a test can check each field.
- Rows Withings lists without any endpoint are left out of the tables and of `devices.json`: Readiness Score ("coming soon", Sleep devices and ScanWatch 2), the Withings Intelligence API (Data Insight, Trends Insight) and the Withings Scores API (Readiness, Health Improvement, Hypertension, Diabetes Risk, CHF Risk), all marked "coming soon".

## Per-device tables

### Body

Family: scales. `model_id`: 7. `model`: "Body". Also called: WBS06.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Weight | `getmeas` type 1 | kg | core | all | yes |

### Body Pro

Family: scales. `model_id`: 9. `model`: "Body Pro".

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Weight | `getmeas` type 1 | kg | core | all | yes |

### Body+

Family: scales. `model_id`: 5. `model`: "Body+". Also called: Body +, WBS05. Not a column of the rendered table; present in the page data (availableOn). The getworkouts model table also lists 13 = Body+.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Weight | `getmeas` type 1 | kg | core | all | yes |
| Fat Mass | `getmeas` type 8 | kg | core | all | yes |
| Fat Free Mass | `getmeas` type 5 | kg | core | all | yes |
| Muscle Mass | `getmeas` type 76 | kg | core | all | yes |
| Bone Mass | `getmeas` type 88 | kg | core | all | yes |
| Water Mass | `getmeas` type 77 | kg | core | all | yes |

### Body Cardio

Family: scales. `model_id`: 6. `model`: "Body Cardio". Also called: WBS04. Not a column of the rendered table; present in the page data (availableOn).

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Weight | `getmeas` type 1 | kg | core | all | yes |
| Fat Mass | `getmeas` type 8 | kg | core | all | yes |
| Fat Free Mass | `getmeas` type 5 | kg | core | all | yes |
| Muscle Mass | `getmeas` type 76 | kg | core | all | yes |
| Bone Mass | `getmeas` type 88 | kg | core | all | yes |
| Water Mass | `getmeas` type 77 | kg | core | all | yes |
| Standing Heart Rate | `getmeas` type 11 | bpm | core | all | yes |
| Pulse Wave Velocity | `getmeas` type 91 | m/s | Advanced Biomarkers | eu | yes |
| Vascular Age | `getmeas` type 155 | years | Advanced Biomarkers | all | yes |

### Body Smart

Family: scales. `model_id`: UNVERIFIED (not documented). `model`: UNVERIFIED (not documented). Also called: WBS13. model / model_id not in the OpenAPI model table: UNVERIFIED.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Weight | `getmeas` type 1 | kg | core | all | yes |
| Fat Mass | `getmeas` type 8 | kg | core | all | yes |
| Fat Free Mass | `getmeas` type 5 | kg | core | all | yes |
| Muscle Mass | `getmeas` type 76 | kg | core | all | yes |
| Bone Mass | `getmeas` type 88 | kg | core | all | yes |
| Water Mass | `getmeas` type 77 | kg | core | all | yes |
| Standing Heart Rate | `getmeas` type 11 | bpm | core | all | yes |

### Body Comp

Family: scales. `model_id`: 18. `model`: "Body Comp". Also called: WBS12.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Weight | `getmeas` type 1 | kg | core | all | yes |
| Fat Mass | `getmeas` type 8 | kg | core | all | yes |
| Fat Free Mass | `getmeas` type 5 | kg | core | all | yes |
| Muscle Mass | `getmeas` type 76 | kg | core | all | yes |
| Bone Mass | `getmeas` type 88 | kg | core | all | yes |
| Water Mass | `getmeas` type 77 | kg | core | all | yes |
| Standing Heart Rate | `getmeas` type 11 | bpm | core | all | yes |
| Pulse Wave Velocity | `getmeas` type 91 | m/s | Advanced Biomarkers | eu | yes |
| Vascular Age | `getmeas` type 155 | years | Advanced Biomarkers | all | yes |
| Visceral Fat | `getmeas` type 170 | index (unitless) | Advanced Biomarkers | all | yes |
| Basal Metabolic Rate | `getmeas` type 226 | kcal/day | Advanced Biomarkers | all | yes |
| Nerve Response Score (NRS) | `getmeas` type 196 | score | Advanced Biomarkers | us | yes |
| Nerve Health Score (NHS) | `getmeas` type 167 | score | Advanced Biomarkers | eu | yes |

### Body Pro 2

Family: scales. `model_id`: 17. `model`: "Body Pro 2". Also called: Body Comp Pro. The Program Member ID guide example returns model "Body Comp Pro" with modelid 17; the spec table names 17 "Body Pro 2".

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Weight | `getmeas` type 1 | kg | core | all | yes |
| Fat Mass | `getmeas` type 8 | kg | core | all | yes |
| Fat Free Mass | `getmeas` type 5 | kg | core | all | yes |
| Muscle Mass | `getmeas` type 76 | kg | core | all | yes |
| Bone Mass | `getmeas` type 88 | kg | core | all | yes |
| Water Mass | `getmeas` type 77 | kg | core | all | yes |
| Standing Heart Rate | `getmeas` type 11 | bpm | core | all | yes |
| Pulse Wave Velocity | `getmeas` type 91 | m/s | Advanced Biomarkers | eu | yes |
| Vascular Age | `getmeas` type 155 | years | Advanced Biomarkers | all | yes |
| Visceral Fat | `getmeas` type 170 | index (unitless) | Advanced Biomarkers | all | yes |
| Basal Metabolic Rate | `getmeas` type 226 | kcal/day | Advanced Biomarkers | all | yes |
| Nerve Response Score (NRS) | `getmeas` type 196 | score | Advanced Biomarkers | us | yes |

### Body Scan

Family: scales. `model_id`: 10. `model`: "Body Scan". Also called: WBS08.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Weight | `getmeas` type 1 | kg | core | all | yes |
| Fat Mass | `getmeas` type 8 | kg | core | all | yes |
| Fat Free Mass | `getmeas` type 5 | kg | core | all | yes |
| Muscle Mass | `getmeas` type 76 | kg | core | all | yes |
| Bone Mass | `getmeas` type 88 | kg | core | all | yes |
| Water Mass | `getmeas` type 77 | kg | core | all | yes |
| Fat Free Mass Segmental | `getmeas` type 173 (position 2,3,10,11,12) | kg | Advanced Biomarkers | all | yes |
| Fat Mass Segmental | `getmeas` type 174 (position 2,3,10,11,12) | kg | Advanced Biomarkers | all | yes |
| Muscle Mass Segmental | `getmeas` type 175 (position 2,3,10,11,12) | kg | Advanced Biomarkers | all | yes |
| Intracellular Water | `getmeas` type 169 | kg | Advanced Biomarkers | all | yes |
| Extracellular Water | `getmeas` type 168 | kg | Advanced Biomarkers | all | yes |
| Standing Heart Rate | `getmeas` type 11 | bpm | core | all | yes |
| Pulse Wave Velocity | `getmeas` type 91 | m/s | Advanced Biomarkers | eu | yes |
| Vascular Age | `getmeas` type 155 | years | Advanced Biomarkers | all | yes |
| Visceral Fat | `getmeas` type 170 | index (unitless) | Advanced Biomarkers | all | yes |
| Basal Metabolic Rate | `getmeas` type 226 | kcal/day | Advanced Biomarkers | all | yes |
| Nerve Response Score (NRS) | `getmeas` type 196 | score | Advanced Biomarkers | us | yes |
| Nerve Health Score (NHS) | `getmeas` type 167 | score | Advanced Biomarkers | eu | yes |
| Nerve Health Score Left Foot | `getmeas` type 158 | score | not stated | all | yes |
| Nerve Health Score Right Foot | `getmeas` type 159 | score | not stated | all | yes |
| Electrochemical Skin Conductance | `getmeas` type 229 | not stated | not stated | all | yes |
| ECG Signal (6-lead) | `heart list` `ecg.signalid` (also `heart get`) | signal id | not stated | all | **UNVERIFIED** |

### Body Scan 2

Family: scales. `model_id`: UNVERIFIED (not documented). `model`: UNVERIFIED (not documented). Also called: BodyScan 2, WBS15. model / model_id not in the OpenAPI model table: UNVERIFIED.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Weight | `getmeas` type 1 | kg | core | all | yes |
| Fat Mass | `getmeas` type 8 | kg | core | all | yes |
| Fat Free Mass | `getmeas` type 5 | kg | core | all | yes |
| Muscle Mass | `getmeas` type 76 | kg | core | all | yes |
| Bone Mass | `getmeas` type 88 | kg | core | all | yes |
| Water Mass | `getmeas` type 77 | kg | core | all | yes |
| Fat Free Mass Segmental | `getmeas` type 173 (position 2,3,10,11,12) | kg | Advanced Biomarkers | all | yes |
| Fat Mass Segmental | `getmeas` type 174 (position 2,3,10,11,12) | kg | Advanced Biomarkers | all | yes |
| Muscle Mass Segmental | `getmeas` type 175 (position 2,3,10,11,12) | kg | Advanced Biomarkers | all | yes |
| Intracellular Water | `getmeas` type 169 | kg | Advanced Biomarkers | all | yes |
| Extracellular Water | `getmeas` type 168 | kg | Advanced Biomarkers | all | yes |
| Standing Heart Rate | `getmeas` type 11 | bpm | core | all | yes |
| Pulse Wave Velocity | `getmeas` type 91 | m/s | Advanced Biomarkers | eu | yes |
| Vascular Age | `getmeas` type 155 | years | Advanced Biomarkers | all | yes |
| Visceral Fat | `getmeas` type 170 | index (unitless) | Advanced Biomarkers | all | yes |
| Basal Metabolic Rate | `getmeas` type 226 | kcal/day | Advanced Biomarkers | all | yes |
| Nerve Response Score (NRS) | `getmeas` type 196 | score | Advanced Biomarkers | us | yes |
| Nerve Health Score (NHS) | `getmeas` type 167 | score | Advanced Biomarkers | eu | yes |
| ECG Signal (6-lead) | `heart list` `ecg.signalid` (also `heart get`) | signal id | not stated | all | **UNVERIFIED** |
| SpO2 | `getmeas` type 54 | % | not stated | all | **UNVERIFIED** |

### BodyFit

Family: scales. `model_id`: UNVERIFIED (not documented). `model`: UNVERIFIED (not documented). Also called: Body Fit, WBS16. model / model_id not documented anywhere (OpenAPI model table stops at 18 Body Comp): UNVERIFIED. Hardware code WBS16 comes from the support comparison article, not from the API.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Weight | `getmeas` type 1 | kg | core | all | yes |
| Fat Mass | `getmeas` type 8 | kg | core | all | yes |
| Fat Free Mass | `getmeas` type 5 | kg | core | all | yes |
| Muscle Mass | `getmeas` type 76 | kg | core | all | yes |
| Bone Mass | `getmeas` type 88 | kg | core | all | yes |
| Water Mass | `getmeas` type 77 | kg | core | all | yes |
| Fat Free Mass Segmental | `getmeas` type 173 (position 2,3,10,11,12) | kg | Advanced Biomarkers | all | yes |
| Fat Mass Segmental | `getmeas` type 174 (position 2,3,10,11,12) | kg | Advanced Biomarkers | all | yes |
| Muscle Mass Segmental | `getmeas` type 175 (position 2,3,10,11,12) | kg | Advanced Biomarkers | all | yes |
| Intracellular Water | `getmeas` type 169 | kg | Advanced Biomarkers | all | yes |
| Extracellular Water | `getmeas` type 168 | kg | Advanced Biomarkers | all | yes |
| Standing Heart Rate | `getmeas` type 11 | bpm | core | all | yes |
| Pulse Wave Velocity | `getmeas` type 91 | m/s | Advanced Biomarkers | eu | yes |
| Vascular Age | `getmeas` type 155 | years | Advanced Biomarkers | all | yes |
| Visceral Fat | `getmeas` type 170 | index (unitless) | Advanced Biomarkers | all | yes |
| Basal Metabolic Rate | `getmeas` type 226 | kcal/day | Advanced Biomarkers | all | yes |
| Fat Ratio | `getmeas` type 6 | % | not stated | all | **UNVERIFIED** |
| Metabolic Age | `getmeas` type 227 | years | not stated | all | **UNVERIFIED** |

### Sleep

Family: sleep. `model_id`: 63. `model`: "Aura Sensor V2". Also called: Sleep sensor. US only per the table note. Spec has one under-mattress sensor id (63, "Aura Sensor V2" in getdevice, "Sleep sensor" in the getworkouts table); which Sleep variants report 63 is UNVERIFIED.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Sleep Score | `sleep getsummary` `sleep_score` | score (0-100) | Advanced Biomarkers | all | yes |
| Sleep Efficiency | `sleep getsummary` `sleep_efficiency` | ratio | core | all | yes |
| Sleep Latency | `sleep getsummary` `sleep_latency` | s | core | all | yes |
| Sleep Time | `sleep getsummary` `total_sleep_time` | s | core | all | yes |
| Time In Bed | `sleep getsummary` `total_timeinbed` | s | core | all | yes |
| Wakeup Latency | `sleep getsummary` `wakeup_latency` | s | core | all | yes |
| Out of bed count | `sleep getsummary` `out_of_bed_count` | count | core | all | yes |
| Asleep Duration | `sleep getsummary` `asleepduration` | s | core | all | yes |
| Deep Sleep Duration | `sleep getsummary` `deepsleepduration` | s | core | all | yes |
| Light Sleep Duration | `sleep getsummary` `lightsleepduration` | s | core | all | yes |
| REM Sleep Duration | `sleep getsummary` `remsleepduration` | s | core | all | yes |
| REM Episodes Count | `sleep getsummary` `nb_rem_episodes` | count | core | all | yes |
| Wake Up Count | `sleep getsummary` `wakeupcount` | count | core | all | yes |
| Awake Duration | `sleep getsummary` `wakeupduration` | s | core | all | yes |
| Heart Rate Variability (Overnight): rmssd | `sleep get` `rmssd` | ms | Advanced Biomarkers | all | yes |
| Heart Rate Variability (Overnight): sdnn_1 | `sleep get` `sdnn_1` | ms | Advanced Biomarkers | all | yes |
| Heart Rate Variability (Overnight): hrv_quality | `sleep get` `hrv_quality` | score | Advanced Biomarkers | all | yes |
| Respiratory Rhythm | `sleep get` `chest_movement_rate` (also `sleep getsummary`) | events/min | Advanced Biomarkers | all | yes |
| Breathing Quality Assessment | `sleep getsummary` `breathing_quality_assessment` | intensity (unit not stated) | Advanced Biomarkers | all | yes |
| Heart Rate | `sleep get` `hr` | bpm | Advanced Biomarkers | all | yes |
| Snoring duration | `sleep getsummary` `snoring` | s | Advanced Biomarkers | all | yes |

### Sleep Analyzer

Family: sleep. `model_id`: UNVERIFIED (not documented). `model`: UNVERIFIED (not documented). EU, Australia and UK only per the table note. model_id UNVERIFIED (probably 63, not documented).

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Sleep Score | `sleep getsummary` `sleep_score` | score (0-100) | Advanced Biomarkers | all | yes |
| Sleep Efficiency | `sleep getsummary` `sleep_efficiency` | ratio | core | all | yes |
| Sleep Latency | `sleep getsummary` `sleep_latency` | s | core | all | yes |
| Sleep Time | `sleep getsummary` `total_sleep_time` | s | core | all | yes |
| Time In Bed | `sleep getsummary` `total_timeinbed` | s | core | all | yes |
| Wakeup Latency | `sleep getsummary` `wakeup_latency` | s | core | all | yes |
| Out of bed count | `sleep getsummary` `out_of_bed_count` | count | core | all | yes |
| Asleep Duration | `sleep getsummary` `asleepduration` | s | core | all | yes |
| Deep Sleep Duration | `sleep getsummary` `deepsleepduration` | s | core | all | yes |
| Light Sleep Duration | `sleep getsummary` `lightsleepduration` | s | core | all | yes |
| REM Sleep Duration | `sleep getsummary` `remsleepduration` | s | core | all | yes |
| REM Episodes Count | `sleep getsummary` `nb_rem_episodes` | count | core | all | yes |
| Wake Up Count | `sleep getsummary` `wakeupcount` | count | core | all | yes |
| Awake Duration | `sleep getsummary` `wakeupduration` | s | core | all | yes |
| Heart Rate Variability (Overnight): rmssd | `sleep get` `rmssd` | ms | Advanced Biomarkers | all | yes |
| Heart Rate Variability (Overnight): sdnn_1 | `sleep get` `sdnn_1` | ms | Advanced Biomarkers | all | yes |
| Heart Rate Variability (Overnight): hrv_quality | `sleep get` `hrv_quality` | score | Advanced Biomarkers | all | yes |
| Snoring duration | `sleep getsummary` `snoring` | s | Advanced Biomarkers | all | yes |
| Heart Rate | `sleep get` `hr` | bpm | Advanced Biomarkers | all | yes |
| Respiration Rate | `sleep get` `rr` | breaths/min | Advanced Biomarkers | all | yes |
| Movement score | `sleep get` `mvt_score` (also `sleep getsummary`) | score (0-255) | Advanced Biomarkers | all | yes |
| Sleep Apnea Index | `sleep getsummary` `apnea_hypopnea_index` | events/h | Advanced Biomarkers | all | yes |

### Sleep Rx

Family: sleep. `model_id`: UNVERIFIED (not documented). `model`: UNVERIFIED (not documented). US only (prescription) per the table note. model_id UNVERIFIED.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Sleep Score | `sleep getsummary` `sleep_score` | score (0-100) | Advanced Biomarkers | all | yes |
| Sleep Efficiency | `sleep getsummary` `sleep_efficiency` | ratio | core | all | yes |
| Sleep Latency | `sleep getsummary` `sleep_latency` | s | core | all | yes |
| Sleep Time | `sleep getsummary` `total_sleep_time` | s | core | all | yes |
| Time In Bed | `sleep getsummary` `total_timeinbed` | s | core | all | yes |
| Wakeup Latency | `sleep getsummary` `wakeup_latency` | s | core | all | yes |
| Out of bed count | `sleep getsummary` `out_of_bed_count` | count | core | all | yes |
| Asleep Duration | `sleep getsummary` `asleepduration` | s | core | all | yes |
| Deep Sleep Duration | `sleep getsummary` `deepsleepduration` | s | core | all | yes |
| Light Sleep Duration | `sleep getsummary` `lightsleepduration` | s | core | all | yes |
| REM Sleep Duration | `sleep getsummary` `remsleepduration` | s | core | all | yes |
| REM Episodes Count | `sleep getsummary` `nb_rem_episodes` | count | core | all | yes |
| Wake Up Count | `sleep getsummary` `wakeupcount` | count | core | all | yes |
| Awake Duration | `sleep getsummary` `wakeupduration` | s | core | all | yes |
| Respiratory Rhythm | `sleep get` `chest_movement_rate` (also `sleep getsummary`) | events/min | Advanced Biomarkers | all | yes |
| Snoring duration | `sleep getsummary` `snoring` | s | Advanced Biomarkers | all | yes |
| Heart Rate | `sleep get` `hr` | bpm | Advanced Biomarkers | all | yes |
| Movement score | `sleep get` `mvt_score` (also `sleep getsummary`) | score (0-255) | Advanced Biomarkers | all | yes |
| Withings AHI | `sleep getsummary` `withings_index` | events/h | Advanced Biomarkers | all | yes |
| Breathing sounds duration | `sleep getsummary` `breathing_sounds` | s | Advanced Biomarkers | all | yes |

### All Watches

Family: watches. `model_id`: 51, 52, 53, 54, 55, 58, 59, 90, 91, 92, 93, 94, 95. `model`: "Pulse", "Activite", "Activite (Pop, Steel)", "Withings Go", "Activite Steel HR", "Pulse HR", "Activite Steel HR Sport Edition", "Move", "Move ECG", "ScanWatch", "ScanWatch 2", "ScanWatch Light". Generic column of the Withings table: every Activity Tracker model.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Steps | `measure getactivity` `steps` (also `measure getintradayactivity`) | count | core | all | yes |
| Distance | `measure getactivity` `distance` (also `measure getintradayactivity`) | m | core | all | yes |
| Calories: calories | `measure getactivity` `calories` | kcal | core | all | yes |
| Calories: totalcalories | `measure getactivity` `totalcalories` | kcal | core | all | yes |
| Intensity: soft | `measure getactivity` `soft` | s | core | all | yes |
| Intensity: moderate | `measure getactivity` `moderate` | s | core | all | yes |
| Intensity: intense | `measure getactivity` `intense` | s | core | all | yes |
| Intensity: active | `measure getactivity` `active` | s | core | all | yes |
| Workouts | `measure getworkouts` `series` | workout objects | core | all | yes |
| Sleep Duration | `sleep getsummary` `total_sleep_time` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): lightsleepduration | `sleep getsummary` `lightsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): deepsleepduration | `sleep getsummary` `deepsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): remsleepduration | `sleep getsummary` `remsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): wakeupduration | `sleep getsummary` `wakeupduration` | s | core | all | yes |
| Sleep Wakeup Counts | `sleep getsummary` `wakeupcount` | count | core | all | yes |

### Steel HR / Pulse HR

Family: watches. `model_id`: 55, 58, 59. `model`: "Activite Steel HR", "Pulse HR", "Activite Steel HR Sport Edition". Also called: Steel HR, Pulse HR.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Steps | `measure getactivity` `steps` (also `measure getintradayactivity`) | count | core | all | yes |
| Distance | `measure getactivity` `distance` (also `measure getintradayactivity`) | m | core | all | yes |
| Calories: calories | `measure getactivity` `calories` | kcal | core | all | yes |
| Calories: totalcalories | `measure getactivity` `totalcalories` | kcal | core | all | yes |
| Intensity: soft | `measure getactivity` `soft` | s | core | all | yes |
| Intensity: moderate | `measure getactivity` `moderate` | s | core | all | yes |
| Intensity: intense | `measure getactivity` `intense` | s | core | all | yes |
| Intensity: active | `measure getactivity` `active` | s | core | all | yes |
| Workouts | `measure getworkouts` `series` | workout objects | core | all | yes |
| Continuous Heart Rate | `measure getintradayactivity` `heart_rate` | bpm | core | all | yes |
| Punctual Heart Rate | `measure getintradayactivity` `heart_rate` | bpm | core | all | yes |
| VO2 Max | `getmeas` type 123 | ml/min/kg | Advanced Biomarkers | all | yes |
| Sleep Heart Rate | `sleep get` `hr` | bpm | core | all | yes |
| Sleep Duration | `sleep getsummary` `total_sleep_time` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): lightsleepduration | `sleep getsummary` `lightsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): deepsleepduration | `sleep getsummary` `deepsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): remsleepduration | `sleep getsummary` `remsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): wakeupduration | `sleep getsummary` `wakeupduration` | s | core | all | yes |
| Sleep Wakeup Counts | `sleep getsummary` `wakeupcount` | count | core | all | yes |

### ScanWatch Light

Family: watches. `model_id`: 95. `model`: "ScanWatch Light". Also called: Scanwatch Light.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Steps | `measure getactivity` `steps` (also `measure getintradayactivity`) | count | core | all | yes |
| Distance | `measure getactivity` `distance` (also `measure getintradayactivity`) | m | core | all | yes |
| Calories: calories | `measure getactivity` `calories` | kcal | core | all | yes |
| Calories: totalcalories | `measure getactivity` `totalcalories` | kcal | core | all | yes |
| Intensity: soft | `measure getactivity` `soft` | s | core | all | yes |
| Intensity: moderate | `measure getactivity` `moderate` | s | core | all | yes |
| Intensity: intense | `measure getactivity` `intense` | s | core | all | yes |
| Intensity: active | `measure getactivity` `active` | s | core | all | yes |
| Workouts | `measure getworkouts` `series` | workout objects | core | all | yes |
| Continuous Heart Rate | `measure getintradayactivity` `heart_rate` | bpm | core | all | yes |
| Punctual Heart Rate | `measure getintradayactivity` `heart_rate` | bpm | core | all | yes |
| VO2 Max | `getmeas` type 123 | ml/min/kg | Advanced Biomarkers | all | yes |
| Sleep Heart Rate | `sleep get` `hr` | bpm | core | all | yes |
| Sleep Duration | `sleep getsummary` `total_sleep_time` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): lightsleepduration | `sleep getsummary` `lightsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): deepsleepduration | `sleep getsummary` `deepsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): remsleepduration | `sleep getsummary` `remsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): wakeupduration | `sleep getsummary` `wakeupduration` | s | core | all | yes |
| Sleep Wakeup Counts | `sleep getsummary` `wakeupcount` | count | core | all | yes |

### ScanWatch

Family: watches. `model_id`: 93. `model`: "ScanWatch". Also called: Scanwatch.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Steps | `measure getactivity` `steps` (also `measure getintradayactivity`) | count | core | all | yes |
| Distance | `measure getactivity` `distance` (also `measure getintradayactivity`) | m | core | all | yes |
| Calories: calories | `measure getactivity` `calories` | kcal | core | all | yes |
| Calories: totalcalories | `measure getactivity` `totalcalories` | kcal | core | all | yes |
| Intensity: soft | `measure getactivity` `soft` | s | core | all | yes |
| Intensity: moderate | `measure getactivity` `moderate` | s | core | all | yes |
| Intensity: intense | `measure getactivity` `intense` | s | core | all | yes |
| Intensity: active | `measure getactivity` `active` | s | core | all | yes |
| Workouts | `measure getworkouts` `series` | workout objects | core | all | yes |
| Continuous Heart Rate | `measure getintradayactivity` `heart_rate` | bpm | core | all | yes |
| Punctual Heart Rate | `measure getintradayactivity` `heart_rate` | bpm | core | all | yes |
| VO2 Max | `getmeas` type 123 | ml/min/kg | Advanced Biomarkers | all | yes |
| Sleep Heart Rate | `sleep get` `hr` | bpm | core | all | yes |
| SpO₂ Auto | `measure getintradayactivity` `spo2_auto` | % | Advanced Biomarkers | all | yes |
| Manual SpO₂ | `getmeas` type 54 | % | core | all | yes |
| Sleep Duration | `sleep getsummary` `total_sleep_time` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): lightsleepduration | `sleep getsummary` `lightsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): deepsleepduration | `sleep getsummary` `deepsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): remsleepduration | `sleep getsummary` `remsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): wakeupduration | `sleep getsummary` `wakeupduration` | s | core | all | yes |
| Sleep Wakeup Counts | `sleep getsummary` `wakeupcount` | count | core | all | yes |
| QRS interval | `getmeas` type 135 | ms | Advanced Biomarkers | all | yes |
| PR interval | `getmeas` type 136 | ms | Advanced Biomarkers | all | yes |
| QT interval | `getmeas` type 137 | ms | Advanced Biomarkers | all | yes |
| Corrected QT interval (QTc) | `getmeas` type 138 | ms | Advanced Biomarkers | all | yes |
| ECG Signal | `heart list` `ecg.signalid` (also `heart get`) | signal id | Advanced Biomarkers | all | yes |
| Atrial Fibrillation (PPG) | `getmeas` type 139 | classification code (values undocumented) | Advanced Biomarkers | all | yes |
| Atrial Fibrillation (ECG) | `getmeas` type 130 | classification code | Advanced Biomarkers | all | yes |

### ScanWatch 2

Family: watches. `model_id`: 94. `model`: "ScanWatch 2". Also called: Scanwatch 2.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Steps | `measure getactivity` `steps` (also `measure getintradayactivity`) | count | core | all | yes |
| Distance | `measure getactivity` `distance` (also `measure getintradayactivity`) | m | core | all | yes |
| Calories: calories | `measure getactivity` `calories` | kcal | core | all | yes |
| Calories: totalcalories | `measure getactivity` `totalcalories` | kcal | core | all | yes |
| Intensity: soft | `measure getactivity` `soft` | s | core | all | yes |
| Intensity: moderate | `measure getactivity` `moderate` | s | core | all | yes |
| Intensity: intense | `measure getactivity` `intense` | s | core | all | yes |
| Intensity: active | `measure getactivity` `active` | s | core | all | yes |
| Workouts | `measure getworkouts` `series` | workout objects | core | all | yes |
| Continuous Heart Rate | `measure getintradayactivity` `heart_rate` | bpm | core | all | yes |
| Punctual Heart Rate | `measure getintradayactivity` `heart_rate` | bpm | core | all | yes |
| VO2 Max | `getmeas` type 123 | ml/min/kg | Advanced Biomarkers | all | yes |
| Sleep Heart Rate | `sleep get` `hr` | bpm | core | all | yes |
| Heart Rate Variability (HRV): rmssd | `measure getintradayactivity` `rmssd` | ms | Advanced Biomarkers | all | yes |
| Heart Rate Variability (HRV): sdnn1 | `measure getintradayactivity` `sdnn1` | ms | Advanced Biomarkers | all | yes |
| Heart Rate Variability (HRV): hrv_quality | `measure getintradayactivity` `hrv_quality` | score | Advanced Biomarkers | all | yes |
| SpO₂ Auto | `measure getintradayactivity` `spo2_auto` | % | Advanced Biomarkers | all | yes |
| Manual SpO₂ | `getmeas` type 54 | % | core | all | yes |
| Core Body Temperature | `measure getintradayactivity` `core_body_temperature` | °C | Advanced Biomarkers | all | yes |
| Core Body Temperature (Night Summary): core_body_temperature_avg | `sleep getsummary` `core_body_temperature_avg` | °C | Advanced Biomarkers | all | yes |
| Core Body Temperature (Night Summary): core_body_temperature_min | `sleep getsummary` `core_body_temperature_min` | °C | Advanced Biomarkers | all | yes |
| Core Body Temperature (Night Summary): core_body_temperature_max | `sleep getsummary` `core_body_temperature_max` | °C | Advanced Biomarkers | all | yes |
| Core Body Temperature (Night Summary): core_body_temperature_status | `sleep getsummary` `core_body_temperature_status` | enum (unknown, usual, elevated) | Advanced Biomarkers | all | yes |
| Sleep Duration | `sleep getsummary` `total_sleep_time` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): lightsleepduration | `sleep getsummary` `lightsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): deepsleepduration | `sleep getsummary` `deepsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): remsleepduration | `sleep getsummary` `remsleepduration` | s | core | all | yes |
| Sleep State Duration (Awake, Light, Deep, REM): wakeupduration | `sleep getsummary` `wakeupduration` | s | core | all | yes |
| Sleep Wakeup Counts | `sleep getsummary` `wakeupcount` | count | core | all | yes |
| Respiratory Rate (RR) | `measure getintradayactivity` `rr` | breaths/min | Advanced Biomarkers | all | yes |
| QRS interval | `getmeas` type 135 | ms | Advanced Biomarkers | all | yes |
| PR interval | `getmeas` type 136 | ms | Advanced Biomarkers | all | yes |
| QT interval | `getmeas` type 137 | ms | Advanced Biomarkers | all | yes |
| Corrected QT interval (QTc) | `getmeas` type 138 | ms | Advanced Biomarkers | all | yes |
| ECG Signal | `heart list` `ecg.signalid` (also `heart get`) | signal id | Advanced Biomarkers | all | yes |
| Atrial Fibrillation (PPG) | `getmeas` type 139 | classification code (values undocumented) | Advanced Biomarkers | all | yes |
| Atrial Fibrillation (ECG) | `getmeas` type 130 | classification code | Advanced Biomarkers | all | yes |

### BPM Connect

Family: blood_pressure. `model_id`: 45. `model`: "BPM Connect".

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Diastolic Blood Pressure | `getmeas` type 9 | mmHg | core | all | yes |
| Systolic Blood Pressure | `getmeas` type 10 | mmHg | core | all | yes |
| Heart Rate | `getmeas` type 11 | bpm | core | all | yes |

### BPM Core

Family: blood_pressure. `model_id`: 44. `model`: "BPM Core".

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Diastolic Blood Pressure | `getmeas` type 9 | mmHg | core | all | yes |
| Systolic Blood Pressure | `getmeas` type 10 | mmHg | core | all | yes |
| Heart Rate | `getmeas` type 11 | bpm | core | all | yes |
| ECG Signal | `heart list` `ecg.signalid` (also `heart get`) | signal id | Advanced Biomarkers | all | yes |

### BPM Connect Pro

Family: blood_pressure. `model_id`: 46. `model`: "BPM Connect Pro".

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Diastolic Blood Pressure | `getmeas` type 9 | mmHg | core | all | yes |
| Systolic Blood Pressure | `getmeas` type 10 | mmHg | core | all | yes |
| Heart Rate | `getmeas` type 11 | bpm | core | all | yes |

### BPM Pro 2

Family: blood_pressure. `model_id`: 47. `model`: "BPM Pro 2".

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Diastolic Blood Pressure | `getmeas` type 9 | mmHg | core | all | yes |
| Systolic Blood Pressure | `getmeas` type 10 | mmHg | core | all | yes |
| Heart Rate | `getmeas` type 11 | bpm | core | all | yes |
| Survey Feature | `answers get` `answers` | survey answers | core | all | yes |

### BPM Vision

Family: blood_pressure. `model_id`: 48. `model`: "BPM Vision".

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Diastolic Blood Pressure | `getmeas` type 9 | mmHg | core | all | yes |
| Systolic Blood Pressure | `getmeas` type 10 | mmHg | core | all | yes |
| Heart Rate | `getmeas` type 11 | bpm | core | all | yes |

### Thermo

Family: thermo. `model_id`: 70. `model`: "Thermo".

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Body Temperature | `getmeas` type 71 | °C | core | all | yes |
| Skin Temperature | `getmeas` type 73 | °C | Advanced Biomarkers | all | yes |

### BeamO

Family: beamo. `model_id`: 71. `model`: "BeamO".

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Body Temperature | `getmeas` type 71 | °C | core | all | yes |
| Heart Rate | `heart list` `heart_rate` | bpm | Advanced Biomarkers | all | yes |
| Pulse Rate | `getmeas` type 11 | bpm | core | all | yes |
| SpO₂ | `getmeas` type 54 | % | core | all | yes |
| ECG Signal | `heart list` `ecg.signalid` (also `heart get`) | signal id | Advanced Biomarkers | all | yes |
| AFib Detection | `getmeas` type 130 | classification code | core | all | yes |
| Stethoscope Signal | `stetho list` `signalid` (also `stetho get`) | signal id | Advanced Biomarkers | all | yes |

### BeamO Pro

Family: beamo. `model_id`: UNVERIFIED (not documented). `model`: UNVERIFIED (not documented). model / model_id not in the OpenAPI model table: UNVERIFIED.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Body Temperature | `getmeas` type 71 | °C | core | all | yes |
| Heart Rate | `heart list` `heart_rate` | bpm | Advanced Biomarkers | all | yes |
| Pulse Rate | `getmeas` type 11 | bpm | core | all | yes |
| SpO₂ | `getmeas` type 54 | % | core | all | yes |
| ECG Signal | `heart list` `ecg.signalid` (also `heart get`) | signal id | Advanced Biomarkers | all | yes |
| AFib Detection | `getmeas` type 130 | classification code | core | all | yes |
| Stethoscope Signal | `stetho list` `signalid` (also `stetho get`) | signal id | Advanced Biomarkers | all | yes |

### U-Scan

Family: uscan. `model_id`: 102. `model`: "WPA02". 102 "WPA02" is the only model of type "Fluid Analyzer" in the spec; that it is U-Scan is inferred, not stated: UNVERIFIED.

| Reading | API source | Unit | Plan | Region | Verified |
|---|---|---|---|---|---|
| Urinary pH | `getmeas` type 147 | pH | core | all | yes |
| Urine Specific Gravity | `getmeas` type 148 | specific gravity (unitless) | core | all | yes |
| Urinary Ketones | `getmeas` type 204 | mmol/L | core | all | yes |
| Urinary Vitamin C | `getmeas` type 205 | mmol/L | core | all | yes |
| Urinary Calcium | `getmeas` type 248 | mmol/L | core | all | yes |
| Urinary Creatinine | `getmeas` type 249 | mmol/L | core | all | yes |
| Calcium/Creatinine Ratio | `getmeas` type 251 | mmol/mmol | core | all | yes |
| Urinary Nitrites | `getmeas` type 151 | µmol/L | core | all | yes |

## Answers to the open questions

### BodyFit (question 2)

- **`model` / `model_id`**: not in the vendor documentation, whose scale models stop at `18 Body Comp`. A live `getmeas` response returned `model` "BodyFit" and `model_id` 20 (see "Verified against a live BodyFit"). The support comparison article gives the hardware code WBS16.
- **The 16 readings are confirmed.** The device table lists exactly these for Body Fit: 1, 8, 5, 76, 88, 77 (core); 173, 174, 175, 169, 168 (Advanced Biomarkers); 11 (core); 91 (Advanced Biomarkers, EU only); 155, 170, 226 (Advanced Biomarkers). No Nerve Response Score (196) and no Nerve Health Score (167) for Body Fit.
- **Fat ratio (6)**: returned by a live BodyFit, although the device table has no Fat Ratio row for any scale.
- **Metabolic age (227)**: returned by a live BodyFit, although no developer page ties 227 to it.
- **Six zones**: marketing and support say "6 body zones (arms, legs, torso, abdomen)". The API documents five segment positions only: `2` right arm, `3` left arm, `10` left leg, `11` right leg, `12` torso. The Body Scan guide likewise names five ("left arm, right arm, left leg, right leg, trunk"). There is no documented position code for abdomen or for a trunk split. **UNVERIFIED** whether BodyFit sends a sixth code; the CLI should print unknown position codes as numbers rather than drop them. (One possibility, not stated anywhere, is that the sixth zone is the visceral fat index, type 170, rather than a segment.)
- Other BodyFit facts from support pages: body composition needs the handle; without it only weight is recorded. Weight-Only Mode turns impedance off. BMI, lean mass, BodyProfile and BodyPath are app features; lean mass corresponds to fat free mass (type 5), BMI has no meastype.

### meastype 139 value codes (question 3)

Not documented. The spec says only "139 Atrial fibrillation result from PPG". The classification table in the spec is given explicitly for type **130** alone. `llms.md` lists 139 with no unit and no values. **UNVERIFIED**: do not reuse the 130 table for 139; print the raw integer.

What the CLI does: a type 139 record has the key `afib_ppg_result`, `unit` `"code"`, the integer in `value`, no `meaning`, and a `note` that reads "undocumented code: Withings publishes no value table for meastype 139 (atrial fibrillation from PPG), so the value is passed through as received and must not be read with the table of type 130". The note is there so that the bare number cannot be mistaken for a decoded value.

### Newer device models (question 4)

No new `model_id` or `model` strings are documented beyond `docs/API-ENDPOINTS.md` section 13 (the live spec is unchanged). Devices that Withings' own pages name but the spec's model table does not contain:

| Device | Where named | Hardware code | `model_id` |
|---|---|---|---|
| BodyFit / Body Fit | device table, support | WBS16 | 20 (live response, 2026-12-02) |
| BodyScan 2 / Body Scan 2 | device table, support | WBS15 | UNVERIFIED |
| Body Smart | device table, support | WBS13 | UNVERIFIED |
| BeamO Pro | device table | not stated | UNVERIFIED |
| Sleep Analyzer, Sleep Rx | device table | not stated | UNVERIFIED (spec has one sleep sensor id, 63) |
| U-Scan | device table | not stated | UNVERIFIED (102 `WPA02`, type Fluid Analyzer, is the likely match) |

Model 17 is "Body Pro 2" in the spec and "Body Comp Pro" in the Program Member ID guide's sample response.

### One weigh-in, several measure groups (question 5)

Not documented. The spec says the opposite in general terms: "For every measure/measurement made, a measure group is created. The measure group purpose is to group together measures that have been taken at the same time." No page says a scale weigh-in is split across groups, and there is no session id field. The fields a group carries that could tie groups together are `date` (when the measures were taken), `deviceid` / `hash_deviceid`, `model` / `model_id`, and `attrib`. If live data shows several groups per weigh-in, joining on `deviceid` plus `date` is the only option the schema offers; whether `date` is identical across such groups is **UNVERIFIED**.

### `attrib` values and `confirmuser` (question 6)

`attrib` values in the spec: `0` captured by a device, belongs to this user, not ambiguous; `1` captured by a device, may belong to other users (ambiguous); `2` entered manually; `4` entered manually during user creation; `5` measure auto (Blood Pressure Monitor only); `7` measure confirmed (user confirmed a detected activity); `8` same as 0; `15` performed in guided conditions (Nerve Health Score). The spec does not say which a scale produces; by their definitions a scale weigh-in is 0 or 8 when attributed, 1 when ambiguous, 15 for a guided nerve scan, and 2 or 4 for manual entries. No page gives a per-device list.

`measure confirmuser`, exact params (spec and guide agree):

```
POST https://wbsapi.withings.net/v2/measure
Authorization: Bearer <access_token>
action=confirmuser
grpid=<measure group id, int64>
is_confirmed=<boolean: 1 or true to confirm, 0 or false to reject>
```

Scope `user.metrics`. Response body is empty apart from `status`.

What is documented is narrower than "resolve attrib 1": the guide presents `confirmuser` as part of **Program Member ID**, a partner feature of the Body Pro 2 scale, where `getmeas` returns a `probability` (0-100) and the partner confirms or rejects (recommended below 70; below 50 the measure is unlikely to be the member's). The guide never mentions `attrib`. Whether `confirmuser` works on an attrib 1 group from a consumer scale such as BodyFit, and whether it changes `attrib`, is **UNVERIFIED**. The consumer route in the support pages is the Withings app: Devices > [Scale] > Unassigned Measurements.

## Where Withings' pages contradict each other

1. **Nerve scores**. Device table: NRS (196) on Body Comp, Body Pro 2, Body Scan, Body Scan 2 (US only); NHS (167) on Body Comp, Body Scan, Body Scan 2 (EU only). Support comparison: NHS on Body Comp and Body Scan "EU and US", NRS on BodyScan 2 only, "No other scale measures nerve health". BodyFit FAQ: BodyFit gets a Nerve Response Score "coming soon".
2. **Pulse Wave Velocity region**. Device table and the BodyFit PWV articles: EU only. The support comparison article marks PWV "only available in EU" for older scales but lists it without that caveat for BodyScan 2 and BodyFit.
3. **Advanced vs core**. The plans page puts "ECG, AFib, SpO2, vascular age, AHI, EDA/NHS" in Advanced Biomarkers only. The device table marks manual SpO2 (54) as core for ScanWatch and BeamO, and AFib detection (130) as core for BeamO while Advanced for watches.
4. **`confirmuser` action name**. Spec and the confirm/reject pages: `action=confirmuser`. The guide's implementation example sends `"action": "confirm"`.
5. **`model_id` vs `modelid`** in `getmeas` groups. Spec schema: `model_id`. Guide sample response: `modelid`. The same sample puts `probability` on the measure in one response and on the group in the next.
6. **Model 17 name**: "Body Pro 2" (spec) vs "Body Comp Pro" (guide sample).
7. **Segments**: five in the API (spec positions, Body Scan guide), six zones in BodyFit and BodyScan 2 marketing.
8. **Fat Mass description**. The device table tooltip for type 8 says "The percentage of body fat"; the spec says type 8 is fat mass weight in kg and type 6 is the ratio.
9. **Vascular age id**: 155 in the spec and the device table, 140 in `llms.md`.
10. **Minimum age for body composition on BodyFit**: 16 in one support article, 18 in another.
11. **Body Scan data points**. The Body Scan guide lists 158, 159 and 229 and omits 5, 8, 76, 77, 88; the device table lists the latter for Body Scan and omits the former. Type 170 appears twice in the guide's table.
12. **ECG on scales**. Support says Body Scan and BodyScan 2 record a 6-lead ECG with AFib detection (and BodyScan 2 SpO2); the device table lists no ECG, AFib or SpO2 row for any scale.
13. **Thermo skin temperature (73)**: the tooltip says "measured at the user's wrist" on a row that belongs to the Thermo thermometer.

## Verified against a live BodyFit (2026-12-02)

Read from one account's `getmeas` and `getdevice` responses; none of it is in the vendor documentation.

- `getmeas` returns `model` "BodyFit" and `model_id` 20. `getdevice` returns `model` null with `model_id` 20 for the same scale, so `wcli devices` names it from the id.
- BodyFit returns fat ratio (6) and metabolic age (227).
- Types 173, 174 and 175 arrive at the five documented positions only (2, 3, 10, 11, 12). No sixth segment code is sent.
- Whole-body values (5, 8, 76, 77, 88, 170, 226, 227) arrive with `position` 6 (between legs). Extracellular and intracellular water (168, 169) arrive with `position` 7, a code the vendor table does not name; it is passed through without a name.
- One weigh-in arrives as two sets of groups with the same timestamp: `attrib` 0 with every reading, and `attrib` 10009 with every reading except weight and fat ratio. 10009 is not in the vendor attribution table and its values are not all identical to the `attrib` 0 ones, so it is passed through unnamed and kept as its own weigh-in.
- Not returned by this scale and account: heart rate (11), vascular age (155), pulse wave velocity (91).

## UNVERIFIED

- The `model` string and `model_id` of BodyScan 2, Body Smart, BeamO Pro, Sleep Analyzer, Sleep Rx; that `102 WPA02` is U-Scan; which Sleep variants report model 63.
- Value codes of meastype 139.
- Whether a weigh-in arrives as several measure groups, and whether their `date` matches.
- Which `attrib` values a scale actually emits; whether `confirmuser` applies to attrib 1 groups outside Program Member ID / Body Pro 2.
- Whether Body Scan / BodyScan 2 ECG, AFib and SpO2 are exposed through `heart list` / `getmeas`.
- Plan tier and region for Body Scan types 158, 159, 229.
- Units of types 135 to 138, 155, 227, 229 (carried over from `docs/API-ENDPOINTS.md`).
- Product pages on withings.com (HTTP 403) were not read; BodyFit facts come from the press release and support articles.
