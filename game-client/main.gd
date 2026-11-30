extends Node3D

const PLAYERS := 16
const TICK_RATE := 64
const CLASSES := ["Пиромант", "Криомант", "Громовик", "Заступник"]
const SPELLS := ["Огненный плевок", "Кольцо жара", "Ледяное копьё", "Ледяная стена", "Громовой клин", "Ветровой толчок", "Теневая метка", "Призрачный шаг"]
const SPELL_COSTS := [1, 3, 1, 3, 2, 2, 1, 2]
const SCHOOL_COLORS := [Color("e77744"), Color("9edbe8"), Color("efc879"), Color("8d80c7")]
const GUEST_FILE := "user://bot_guest.json"
const SETTINGS_FILE := "user://settings.json"
const SCHOOL_NAMES := ["ПЛАМЯ", "ИНЕЙ", "ГРОМ", "ТЕНЬ"]
var server_url := "https://games.sejkeee.tech"
var access := ""
var ticket := ""
var udp := PacketPeerUDP.new()
var packet_batch: Array[PackedByteArray] = []
var match_ready := false
var local_slot := 0
var sequence := 0
var yaw := 0.0
var pitch := -0.25
var status_time := 0.0
var network_tick := 0
var last_snapshot_time := 0.0
var players: Array[Node3D] = []
var remote_frame_ticks := PackedInt32Array()
var remote_frame_positions: Array[PackedVector3Array] = []
var remote_frame_angles: Array[PackedFloat32Array] = []
var remote_render_tick := -1.0
var remote_initialized: Array[bool] = []
var predicted_position := Vector3.ZERO
var prediction_ready := false
var prediction_positions: Array[Vector3] = []
var prediction_sequences := PackedInt32Array()
var player_hp_cache: Array[int] = []
var player_team_cache := PackedByteArray()
var player_mark_cache := PackedByteArray()
var left_sleeves: Array[Node3D] = []
var right_sleeves: Array[Node3D] = []
var staves: Array[Node3D] = []
var bodies: Array[Node3D] = []
var hoods: Array[Node3D] = []
var cast_animation_skill := PackedInt32Array()
var cast_animation_time := PackedFloat32Array()
var cast_event_codes := PackedByteArray()
var camera: Camera3D
var camera_follow_position := Vector3.ZERO
var camera_follow_slot := -1
var fog_mesh: ImmediateMesh
var overlay: PanelContainer
var login_field: LineEdit
var password_field: LineEdit
var class_field: OptionButton
var status_label: Label
var hud: Label
var hud_panel: PanelContainer
var vitals_panel: PanelContainer
var vitals_label: Label
var health_bar: ProgressBar
var armor_bar: ProgressBar
var stats_panel: PanelContainer
var stats_label: Label
var pickup_panel: PanelContainer
var pickup_label: Label
var crosshair: Label
var current_hp := 100
var current_armor := 0
var current_kits := 0
var current_plates := 0
var local_state := 0
var down_seconds := 0
var mate_hp := 100
var current_spells := [0, 0]
var current_cool := [0.0, 0.0]
var current_mana := [0, 0, 0, 0]
var loot_nodes: Array[Node3D] = []
var loot_kinds: Array[int] = []
var loot_values: Array[int] = []
var wall_nodes: Array[Node3D] = []
var zone_nodes: Array[Node3D] = []
var obstacle_points: Array[Vector3] = []
var ping_node: Node3D
var selected_school := 0
var selected_region := 0
var region_chosen := false
var landing_seconds := 0
var fog_radius := 240.0
var hud_timer := 0.0
var result_message := ""
var active_request := false
var bot_match := false
var menu_button: Button
var ember_lights: Array[OmniLight3D] = []
var invert_mouse_x := false
var invert_mouse_y := false
var mouse_sensitivity := 0.003
var mana_labels: Array[Label] = []
var spell_fx: Array[Node3D] = []
var spell_fx_life: Array[float] = []
var spell_fx_duration: Array[float] = []
var spell_fx_skill: Array[int] = []
var spell_fx_direction: Array[Vector3] = []
var next_spell_fx := 0
var spell_fx_cooldown := 0.0
var spell_light: OmniLight3D
var spell_light_life := 0.0
var sent_times := PackedFloat64Array()
var last_ack := -1
var ping_ms := -1
var down_snapshot_times := {}
var up_loss_samples: Array[Vector3i] = []
var input_loss_cursor := -1
var last_input_ack := -1
var last_input_ack_time := 0
var down_loss_percent := -1
var up_loss_percent := -1
var interact_until := 0.0
var movement_frame_delta := 0.0

func _ready() -> void:
	Engine.max_fps = 60
	Engine.physics_ticks_per_second = TICK_RATE
	sent_times.resize(65536)
	prediction_positions.resize(256)
	prediction_sequences.resize(256)
	prediction_sequences.fill(-1)
	cast_animation_skill.resize(PLAYERS)
	cast_animation_skill.fill(-1)
	cast_animation_time.resize(PLAYERS)
	cast_event_codes.resize(PLAYERS)
	player_team_cache.resize(PLAYERS)
	player_team_cache.fill(255)
	player_mark_cache.resize(PLAYERS)
	player_mark_cache.fill(255)
	for arg in OS.get_cmdline_user_args():
		if arg.begins_with("--server="):
			server_url = arg.trim_prefix("--server=").trim_suffix("/")
	_load_settings()
	_build_world()
	_build_ui()
	call_deferred("_warm_spell_fx")
	set_process(true)
	set_physics_process(true)

func _warm_spell_fx() -> void:
	var splash := CanvasLayer.new()
	splash.layer = 100
	add_child(splash)
	var backdrop := ColorRect.new()
	backdrop.color = Color("111419")
	backdrop.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
	splash.add_child(backdrop)
	var logo := TextureRect.new()
	logo.texture = load("res://logo.png")
	logo.expand_mode = TextureRect.EXPAND_IGNORE_SIZE
	logo.stretch_mode = TextureRect.STRETCH_KEEP_ASPECT_CENTERED
	logo.set_anchors_and_offsets_preset(Control.PRESET_CENTER)
	logo.custom_minimum_size = Vector2(420, 210)
	logo.position = Vector2(-210, -105)
	splash.add_child(logo)
	for effect in spell_fx:
		effect.visible = true
		for piece in effect.get_children():
			piece.visible = true
	for frame in 8:
		await get_tree().process_frame
	for effect in spell_fx:
		effect.visible = false
	splash.queue_free()

func _load_settings() -> void:
	if not FileAccess.file_exists(SETTINGS_FILE):
		return
	var data: Variant = JSON.parse_string(FileAccess.get_file_as_string(SETTINGS_FILE))
	if data is Dictionary:
		invert_mouse_x = bool(data.get("invert_mouse_x", false))
		invert_mouse_y = bool(data.get("invert_mouse_y", false))

func _save_settings() -> void:
	var file := FileAccess.open(SETTINGS_FILE, FileAccess.WRITE)
	if file != null:
		file.store_string(JSON.stringify({"invert_mouse_x": invert_mouse_x, "invert_mouse_y": invert_mouse_y}))

func _set_invert_mouse_x(value: bool) -> void:
	invert_mouse_x = value
	_save_settings()

func _set_invert_mouse_y(value: bool) -> void:
	invert_mouse_y = value
	_save_settings()

func _mesh_box(size: Vector3, color: Color) -> MeshInstance3D:
	var mesh := BoxMesh.new()
	mesh.size = size
	var material := StandardMaterial3D.new()
	material.albedo_color = color
	material.roughness = 1.0
	mesh.material = material
	var instance := MeshInstance3D.new()
	instance.mesh = mesh
	return instance

func _mesh_column(radius: float, height: float, color: Color, sides: int = 6) -> MeshInstance3D:
	var mesh := CylinderMesh.new()
	mesh.top_radius = radius * 0.82
	mesh.bottom_radius = radius
	mesh.height = height
	mesh.radial_segments = sides
	mesh.rings = 1
	var material := StandardMaterial3D.new()
	material.albedo_color = color
	material.roughness = 0.95
	mesh.material = material
	var piece := MeshInstance3D.new()
	piece.mesh = mesh
	return piece

func _mesh_cone(radius: float, height: float, color: Color, sides: int = 6) -> MeshInstance3D:
	var piece := _mesh_column(radius, height, color, sides)
	(piece.mesh as CylinderMesh).top_radius = 0.06
	return piece

func _mesh_gem(radius: float, color: Color, glow: bool = false) -> MeshInstance3D:
	var mesh := SphereMesh.new()
	mesh.radius = radius
	mesh.height = radius * 2.0
	mesh.radial_segments = 6
	mesh.rings = 3
	var material := StandardMaterial3D.new()
	material.albedo_color = color
	material.roughness = 0.65
	if glow:
		material.emission_enabled = true
		material.emission = color
		material.emission_energy_multiplier = 0.85
	mesh.material = material
	var piece := MeshInstance3D.new()
	piece.mesh = mesh
	return piece

func _glow_material(color: Color) -> StandardMaterial3D:
	var material := StandardMaterial3D.new()
	material.shading_mode = BaseMaterial3D.SHADING_MODE_UNSHADED
	material.albedo_color = color
	return material

func _build_spell_fx() -> void:
	for index in 16:
		var effect := Node3D.new()
		for piece_index in 3:
			var segment := _mesh_box(Vector3(0.16, 0.16, 1.0), SCHOOL_COLORS[0])
			segment.mesh.material = _glow_material(SCHOOL_COLORS[0])
			effect.add_child(segment)
		var burst := _mesh_gem(0.55, SCHOOL_COLORS[0], true)
		effect.add_child(burst)
		var circle_mesh := TorusMesh.new()
		circle_mesh.inner_radius = 0.62
		circle_mesh.outer_radius = 0.73
		circle_mesh.rings = 5
		circle_mesh.ring_segments = 16
		circle_mesh.material = _glow_material(SCHOOL_COLORS[0])
		var circle := MeshInstance3D.new()
		circle.mesh = circle_mesh
		circle.position.y = -1.25
		effect.add_child(circle)
		for shard_index in 3:
			var shard := _mesh_gem(0.24, SCHOOL_COLORS[0], true)
			shard.visible = false
			effect.add_child(shard)
		effect.visible = false
		add_child(effect)
		spell_fx.append(effect)
		spell_fx_life.append(0.0)
		spell_fx_duration.append(0.0)
		spell_fx_skill.append(-1)
		spell_fx_direction.append(Vector3.ZERO)
	spell_light = OmniLight3D.new()
	spell_light.omni_range = 11.0
	spell_light.light_energy = 1.4
	spell_light.shadow_enabled = false
	spell_light.visible = false
	add_child(spell_light)

func _set_spell_segment(effect: Node3D, index: int, start: Vector3, end: Vector3, width: float) -> void:
	var segment := effect.get_child(index) as MeshInstance3D
	segment.visible = true
	segment.scale = Vector3(width / 0.16, width / 0.16, start.distance_to(end))
	segment.position = (start + end) * 0.5
	segment.look_at(effect.to_global(end), Vector3.UP)

func _spawn_spell_fx(skill: int, caster_slot: int = -1) -> void:
	if caster_slot < 0:
		caster_slot = local_slot
	var index := next_spell_fx
	next_spell_fx = (next_spell_fx + 1) % spell_fx.size()
	var effect := spell_fx[index]
	var school := skill - 8 if skill >= 8 else int(skill / 2)
	var color: Color = SCHOOL_COLORS[school]
	var cast_yaw := yaw if caster_slot == local_slot else -players[caster_slot].rotation.y
	var direction := Vector3(cos(cast_yaw), 0, sin(cast_yaw))
	var side := Vector3(-direction.z, 0, direction.x)
	effect.position = players[caster_slot].position + Vector3(0, 1.45, 0)
	for segment_index in 3:
		effect.get_child(segment_index).visible = false
	var burst := effect.get_child(3) as MeshInstance3D
	burst.visible = true
	burst.position = Vector3.ZERO
	burst.scale = Vector3.ONE
	(burst.mesh.material as StandardMaterial3D).albedo_color = color
	(burst.mesh.material as StandardMaterial3D).emission = color
	var circle := effect.get_child(4) as MeshInstance3D
	circle.visible = false
	circle.position = Vector3(0, -1.25, 0)
	circle.rotation = Vector3.ZERO
	circle.scale = Vector3.ONE
	(circle.mesh.material as StandardMaterial3D).albedo_color = color
	(circle.mesh.material as StandardMaterial3D).emission = color
	for shard_index in 3:
		var shard := effect.get_child(5 + shard_index) as MeshInstance3D
		shard.visible = false
		shard.scale = Vector3.ONE
		(shard.mesh.material as StandardMaterial3D).albedo_color = color
		(shard.mesh.material as StandardMaterial3D).emission = color
	match skill:
		0: # Fire spit: a compact bolt with trailing embers.
			_set_spell_segment(effect, 0, direction, direction * 5.0, 0.42)
			burst.position = direction * 5.0
			for j in 3:
				var shard := effect.get_child(5 + j) as Node3D
				shard.visible = true
				shard.position = direction * float(j + 1) + side * float(j - 1) * 0.28
		1: # Heat ring: an expanding ground rune.
			circle.visible = true
			burst.position = Vector3(0, -1.0, 0)
		2: # Ice spear: a long narrow thrust.
			_set_spell_segment(effect, 0, direction * 0.7, direction * 8.0, 0.14)
			burst.position = direction * 8.0
			burst.scale = Vector3(0.5, 0.5, 1.8)
		3: # Ice wall: three shards rise at the placement point.
			effect.position += direction * 6.0
			circle.visible = true
			for j in 3:
				var shard := effect.get_child(5 + j) as Node3D
				shard.visible = true
				shard.position = side * float(j - 1) * 1.25 + Vector3(0, -0.9, 0)
				shard.scale = Vector3(1.8, 0.1, 1.8)
		4: # Lightning cleave: a zigzag fork.
			_set_spell_segment(effect, 0, Vector3.ZERO, direction * 3.0 + side * 0.8, 0.2)
			_set_spell_segment(effect, 1, direction * 3.0 + side * 0.8, direction * 6.0 - side * 0.6, 0.15)
			_set_spell_segment(effect, 2, direction * 6.0 - side * 0.6, direction * 9.0, 0.22)
			burst.position = direction * 9.0
		5: # Wind push: a vertical moving wave.
			circle.visible = true
			circle.rotation.x = PI / 2.0
			circle.position = direction * 2.0
			burst.position = direction * 2.0
		6: # Shadow mark: a thin ray and target seal.
			_set_spell_segment(effect, 0, Vector3.ZERO, direction * 9.0, 0.07)
			circle.visible = true
			circle.position = direction * 9.0 - Vector3(0, 1.0, 0)
			burst.position = direction * 9.0
		7: # Ghost step: a departure and arrival portal.
			circle.visible = true
			circle.position = direction * 5.0 - Vector3(0, 0.7, 0)
			burst.position = direction * 5.0
			for j in 3:
				var shard := effect.get_child(5 + j) as Node3D
				shard.visible = true
				shard.position = side * float(j - 1) * 0.6 - direction * 0.6
		_: # Basic school attack.
			_set_spell_segment(effect, 0, Vector3.ZERO, direction * 8.0, 0.18)
			burst.position = direction * 8.0
	effect.scale = Vector3.ONE
	effect.visible = true
	spell_fx_skill[index] = skill
	spell_fx_direction[index] = direction
	spell_fx_duration[index] = 0.5 if skill == 1 or skill == 3 else 0.38
	spell_fx_life[index] = spell_fx_duration[index]
	spell_light.position = effect.position + direction * 4.0
	spell_light.light_color = color
	spell_light.visible = true
	spell_light_life = 0.24
	_play_cast_animation(caster_slot, skill)

func _spawn_hit_fx(at: Vector3) -> void:
	var index := next_spell_fx
	next_spell_fx = (next_spell_fx + 1) % spell_fx.size()
	var effect := spell_fx[index]
	effect.position = at + Vector3(0, 1.5, 0)
	for segment_index in 3:
		effect.get_child(segment_index).visible = false
	effect.get_child(4).visible = false
	for shard_index in 3:
		effect.get_child(5 + shard_index).visible = false
	var burst := effect.get_child(3) as MeshInstance3D
	burst.position = Vector3.ZERO
	(burst.mesh.material as StandardMaterial3D).albedo_color = Color("f2b06b")
	(burst.mesh.material as StandardMaterial3D).emission = Color("f2b06b")
	effect.scale = Vector3.ONE
	effect.visible = true
	spell_fx_skill[index] = -1
	spell_fx_duration[index] = 0.22
	spell_fx_life[index] = 0.22
	spell_light.position = effect.position
	spell_light.light_color = Color("f2b06b")
	spell_light.visible = true
	spell_light_life = 0.22

func _update_spell_fx(delta: float) -> void:
	spell_light_life -= delta
	if spell_light_life <= 0.0:
		spell_light.visible = false
	for index in spell_fx.size():
		if spell_fx_life[index] <= 0.0:
			continue
		spell_fx_life[index] -= delta
		if spell_fx_life[index] <= 0.0:
			spell_fx[index].visible = false
		else:
			var progress := 1.0 - spell_fx_life[index] / spell_fx_duration[index]
			var skill := spell_fx_skill[index]
			var effect := spell_fx[index]
			var circle := effect.get_child(4) as Node3D
			match skill:
				0, 2:
					effect.position += spell_fx_direction[index] * delta * (16.0 if skill == 0 else 22.0)
					effect.scale = Vector3.ONE * (1.0 - progress * 0.55)
				1:
					circle.scale = Vector3.ONE * (0.3 + progress * 4.0)
				3:
					for j in 3:
						var shard := effect.get_child(5 + j) as Node3D
						shard.scale.y = 0.1 + minf(1.0, progress * 4.0) * 7.0
						shard.position.y = -0.9 + minf(1.0, progress * 4.0) * 1.3
				5:
					circle.position += spell_fx_direction[index] * delta * 13.0
					circle.scale = Vector3.ONE * (0.5 + progress * 2.4)
				6, 7:
					circle.scale = Vector3.ONE * (0.5 + progress * 1.8)
				_:
					effect.scale = Vector3.ONE * clampf(1.0 - progress * 0.75, 0.15, 1.0)

func _play_cast_animation(slot: int, skill: int) -> void:
	cast_animation_skill[slot] = skill
	cast_animation_time[slot] = 0.42

func _update_cast_animations(delta: float) -> void:
	for slot in PLAYERS:
		if cast_animation_time[slot] <= 0.0:
			continue
		cast_animation_time[slot] = maxf(0.0, cast_animation_time[slot] - delta)
		var phase := 1.0 - cast_animation_time[slot] / 0.42
		var pulse := sin(phase * PI)
		var left := left_sleeves[slot]
		var right := right_sleeves[slot]
		var staff := staves[slot]
		left.rotation = Vector3(-0.25, 0, 0)
		right.rotation = Vector3(0.25, 0, 0)
		staff.rotation = Vector3.ZERO
		bodies[slot].position.y = 0.78
		hoods[slot].position.y = 2.04
		match cast_animation_skill[slot]:
			0, 8, 9, 10, 11: # Fire bolt and basic attack thrust.
				right.rotation.z = -1.1 * pulse
				staff.rotation.z = -0.55 * pulse
			1: # Fire ring: both arms open.
				left.rotation.z = 0.9 * pulse
				right.rotation.z = -0.9 * pulse
			2: # Ice spear: overhead stab.
				right.rotation.x += 1.4 * pulse
				staff.rotation.x = 0.9 * pulse
			3: # Ice wall: two-handed slam.
				left.rotation.z = -1.0 * pulse
				right.rotation.z = 1.0 * pulse
				bodies[slot].position.y -= 0.22 * pulse
			4: # Lightning cleave: sharp lateral slash.
				right.rotation.y = 1.5 * sin(phase * TAU)
				staff.rotation.y = 0.9 * sin(phase * TAU)
			5: # Wind push: outward sweep.
				left.rotation.y = -1.1 * pulse
				right.rotation.y = 1.1 * pulse
			6: # Shadow mark: precise pointing gesture.
				left.rotation.z = -0.45 * pulse
				right.rotation.z = -1.35 * pulse
			7: # Ghost step: crouch and fold arms.
				bodies[slot].position.y -= 0.5 * pulse
				hoods[slot].position.y -= 0.5 * pulse
				left.rotation.x -= 0.8 * pulse
				right.rotation.x += 0.8 * pulse
		if cast_animation_time[slot] <= 0.0:
			cast_animation_skill[slot] = -1

func _add_tree(at: Vector3) -> void:
	var trunk := _mesh_column(1.2, 7, Color("584a43"), 5)
	trunk.position = at + Vector3(0, 3.5, 0)
	add_child(trunk)
	for level in 3:
		var crown := _mesh_column(4.5 - level, 4.5, Color("304d49").lightened(level * 0.08), 5)
		crown.position = at + Vector3(0, 7 + level * 2.7, 0)
		add_child(crown)

func _add_brazier(at: Vector3) -> void:
	var base := _mesh_column(2.3, 1.0, Color("5b5650"), 6)
	base.position = at + Vector3(0, 0.5, 0)
	add_child(base)
	var bowl := _mesh_column(1.45, 1.0, Color("26282a"), 6)
	bowl.position = at + Vector3(0, 1.5, 0)
	add_child(bowl)
	var flame := _mesh_gem(1.45, Color("f2a156"), true)
	flame.position = at + Vector3(0, 2.7, 0)
	add_child(flame)
	var light := OmniLight3D.new()
	light.light_color = Color("ffad69")
	light.light_energy = 1.8
	light.omni_range = 24
	light.shadow_enabled = false
	light.position = at + Vector3(0, 3.5, 0)
	add_child(light)
	ember_lights.append(light)

func _panel_style(background: Color, border: Color, radius: int) -> StyleBoxFlat:
	var style := StyleBoxFlat.new()
	style.bg_color = background
	style.border_color = border
	style.set_border_width_all(2)
	style.set_corner_radius_all(radius)
	style.content_margin_left = 18
	style.content_margin_right = 18
	style.content_margin_top = 16
	style.content_margin_bottom = 16
	return style

func _style_button(button: Button, primary: bool = false) -> void:
	button.custom_minimum_size.y = 42
	button.add_theme_font_size_override("font_size", 16)
	button.add_theme_color_override("font_color", Color("f8ebd4"))
	button.add_theme_color_override("font_hover_color", Color("fff5df"))
	button.add_theme_stylebox_override("normal", _panel_style(Color("935b3e") if primary else Color("26343b"), Color("d4a86a") if primary else Color("607178"), 7))
	button.add_theme_stylebox_override("hover", _panel_style(Color("b1734c") if primary else Color("3b5056"), Color("f7cc8d"), 7))
	button.add_theme_stylebox_override("pressed", _panel_style(Color("74452f") if primary else Color("1b292e"), Color("d4a86a"), 7))

func _style_input(field: LineEdit) -> void:
	field.custom_minimum_size.y = 39
	field.add_theme_color_override("font_color", Color("f7ecdd"))
	field.add_theme_color_override("font_placeholder_color", Color("aab5b1"))
	field.add_theme_stylebox_override("normal", _panel_style(Color("17242b"), Color("526368"), 5))
	field.add_theme_stylebox_override("focus", _panel_style(Color("1e3038"), Color("d4a86a"), 5))

func _bar_style(color: Color) -> StyleBoxFlat:
	var style := StyleBoxFlat.new()
	style.bg_color = color
	style.set_corner_radius_all(3)
	return style

func _rune_style(color: Color) -> StyleBoxFlat:
	var style := StyleBoxFlat.new()
	style.bg_color = Color("1b2930")
	style.border_color = color
	style.set_border_width_all(1)
	style.set_corner_radius_all(5)
	style.content_margin_left = 8
	style.content_margin_right = 8
	style.content_margin_top = 4
	style.content_margin_bottom = 4
	return style

func _update_fog_ring() -> void:
	if fog_mesh == null:
		return
	fog_mesh.clear_surfaces()
	if fog_radius <= 1.0:
		return
	fog_mesh.surface_begin(Mesh.PRIMITIVE_TRIANGLES)
	for index in 64:
		var a := float(index) * TAU / 64.0
		var b := float(index + 1) * TAU / 64.0
		var outer_a := Vector3(cos(a) * fog_radius, 0.08, sin(a) * fog_radius)
		var inner_a := Vector3(cos(a) * (fog_radius - 1.0), 0.08, sin(a) * (fog_radius - 1.0))
		var outer_b := Vector3(cos(b) * fog_radius, 0.08, sin(b) * fog_radius)
		var inner_b := Vector3(cos(b) * (fog_radius - 1.0), 0.08, sin(b) * (fog_radius - 1.0))
		for vertex in [outer_a, inner_a, outer_b, inner_a, inner_b, outer_b]:
			fog_mesh.surface_add_vertex(vertex)
	fog_mesh.surface_end()

func _build_world() -> void:
	var world := WorldEnvironment.new()
	world.environment = Environment.new()
	var sky_material := ProceduralSkyMaterial.new()
	sky_material.sky_top_color = Color("1c2637")
	sky_material.sky_horizon_color = Color("b77564")
	sky_material.ground_horizon_color = Color("6a6761")
	sky_material.ground_bottom_color = Color("293b3c")
	var sky := Sky.new()
	sky.sky_material = sky_material
	world.environment.sky = sky
	world.environment.background_mode = Environment.BG_SKY
	world.environment.ambient_light_source = Environment.AMBIENT_SOURCE_COLOR
	world.environment.ambient_light_color = Color("82969c")
	world.environment.ambient_light_energy = 0.25
	world.environment.tonemap_mode = Environment.TONE_MAPPER_FILMIC
	world.environment.fog_enabled = true
	world.environment.fog_light_color = Color("45545a")
	world.environment.fog_density = 0.004
	add_child(world)
	var sun := DirectionalLight3D.new()
	sun.rotation_degrees = Vector3(-42, -38, 0)
	sun.light_color = Color("ffd2a0")
	sun.light_energy = 0.75
	sun.shadow_enabled = true
	sun.directional_shadow_max_distance = 95
	add_child(sun)
	var floor := _mesh_box(Vector3(480, 1, 480), Color("34423f"))
	floor.position.y = -0.6
	add_child(floor)
	for row in 8:
		for column in 8:
			var color := Color("3a4742") if (row + column) % 2 == 0 else Color("40504a")
			var tile := _mesh_box(Vector3(60, 0.04, 60), color)
			tile.position = Vector3(-210 + column * 60, -0.075, -210 + row * 60)
			add_child(tile)
	fog_mesh = ImmediateMesh.new()
	var fog_material := StandardMaterial3D.new()
	fog_material.shading_mode = BaseMaterial3D.SHADING_MODE_UNSHADED
	fog_material.albedo_color = Color("e6a27d")
	var fog_visual := MeshInstance3D.new()
	fog_visual.mesh = fog_mesh
	fog_visual.material_override = fog_material
	add_child(fog_visual)
	_update_fog_ring()
	var areas := [Vector3(0, 0, 0), Vector3(0, 0, -145), Vector3(145, 0, 0), Vector3(0, 0, 145)]
	var colors := [Color("74645a"), Color("3e6157"), Color("76644d"), Color("576a70")]
	for i in 4:
		var center: Vector3 = areas[i]
		var foundation := _mesh_column(34, 0.45, Color("363a3a"), 8)
		foundation.position = center + Vector3(0, -0.02, 0)
		add_child(foundation)
		var platform := _mesh_box(Vector3(42, 0.25, 42), colors[i])
		platform.position = center
		add_child(platform)
		var altar := _mesh_column(4, 2.2, Color("67645f"), 8)
		altar.position = center + Vector3(0, 1.2, 0)
		add_child(altar)
		var rune := _mesh_gem(1.7, SCHOOL_COLORS[i], true)
		rune.position = center + Vector3(0, 3.0, 0)
		add_child(rune)
		for n in 12:
			var angle := float(n) * TAU / 12.0
			var height := 4.0 + float(n % 3)
			var pillar := _mesh_column(1.3, height, colors[i].lightened(0.12), 5)
			pillar.position = center + Vector3(cos(angle) * 32, height * 0.5, sin(angle) * 32)
			obstacle_points.append(Vector3(pillar.position.x, 0, pillar.position.z))
			add_child(pillar)
			var cap := _mesh_gem(0.75, SCHOOL_COLORS[i], true)
			cap.position = pillar.position + Vector3(0, height * 0.5 + 0.4, 0)
			add_child(cap)
		if i > 0:
			_add_brazier(center + Vector3(19, 0, 19))
			_add_brazier(center + Vector3(-19, 0, -19))
	for x in [-190, -95, 95, 190]:
		for z in [-190, -95, 95, 190]:
			_add_tree(Vector3(x, 0, z))
	for angle_index in 16:
		var angle := TAU * float(angle_index) / 16.0
		var distant := _mesh_column(9 + float(angle_index % 4) * 2, 20 + float(angle_index % 5) * 8, Color("303c3b"), 5)
		distant.position = Vector3(cos(angle) * 270, -1, sin(angle) * 270)
		add_child(distant)
	for i in PLAYERS:
		var character := Node3D.new()
		var robe_color := Color.from_hsv(float(i / 2) / 8.0, 0.52, 0.74)
		var body := _mesh_column(0.8, 1.5, robe_color, 7)
		(body.mesh as CylinderMesh).top_radius = 0.48
		body.position.y = 0.78
		character.add_child(body)
		bodies.append(body)
		var cape := _mesh_column(0.73, 1.35, Color("302d3a"), 5)
		(cape.mesh as CylinderMesh).top_radius = 0.28
		cape.position = Vector3(-0.32, 0.84, 0)
		character.add_child(cape)
		var belt := _mesh_column(0.55, 0.17, Color("3b3331"), 7)
		belt.position.y = 1.08
		character.add_child(belt)
		var hood := _mesh_cone(0.56, 0.85, robe_color, 7)
		hood.position = Vector3(0, 2.04, 0)
		(hood.mesh as PrimitiveMesh).material = (body.mesh as PrimitiveMesh).material
		character.add_child(hood)
		hoods.append(hood)
		var face := _mesh_gem(0.31, Color("211f28"))
		face.position = Vector3(0.31, 1.87, 0)
		face.visibility_range_end = 55.0
		character.add_child(face)
		for side in [-1, 1]:
			var sleeve := _mesh_column(0.24, 0.78, robe_color.darkened(0.12), 5)
			sleeve.position = Vector3(0.03, 1.28, float(side) * 0.64)
			sleeve.rotation.x = float(side) * 0.25
			sleeve.visibility_range_end = 45.0
			character.add_child(sleeve)
			if side < 0:
				left_sleeves.append(sleeve)
			else:
				right_sleeves.append(sleeve)
			var eye := _mesh_gem(0.055, SCHOOL_COLORS[i % 4], true)
			eye.position = Vector3(0.60, 1.9, float(side) * 0.13)
			eye.visibility_range_end = 32.0
			character.add_child(eye)
		var staff := _mesh_column(0.075, 2.2, Color("5a4944"), 5)
		staff.position = Vector3(0.17, 1.1, 0.95)
		staff.visibility_range_end = 60.0
		character.add_child(staff)
		staves.append(staff)
		var focus := _mesh_gem(0.22, SCHOOL_COLORS[i % 4], true)
		focus.position = Vector3(0.17, 2.25, 0.95)
		focus.visibility_range_end = 60.0
		character.add_child(focus)
		character.visible = false
		add_child(character)
		players.append(character)
		remote_initialized.append(false)
		player_hp_cache.append(-1)
	for i in 16:
		var loot := Node3D.new()
		var crystal := _mesh_gem(0.54, Color("d8754a"), true)
		crystal.position.y = 0.5
		loot.add_child(crystal)
		loot.visible = false
		add_child(loot)
		loot_nodes.append(loot)
		loot_kinds.append(-1)
		loot_values.append(-1)
	for i in 8:
		var wall := Node3D.new()
		for shard_index in 3:
			var ice := _mesh_cone(0.72, 2.8 + float(shard_index % 2) * 0.7, Color("87c9db").lightened(float(shard_index) * 0.08), 5)
			ice.position = Vector3(float(shard_index - 1) * 1.3, 1.4, 0)
			wall.add_child(ice)
		wall.visible = false
		add_child(wall)
		wall_nodes.append(wall)
		var zone := Node3D.new()
		var circle_mesh := TorusMesh.new()
		circle_mesh.inner_radius = 2.75
		circle_mesh.outer_radius = 3.0
		circle_mesh.rings = 6
		circle_mesh.ring_segments = 24
		circle_mesh.material = _glow_material(Color("ee7647"))
		var circle := MeshInstance3D.new()
		circle.mesh = circle_mesh
		circle.position.y = 0.13
		zone.add_child(circle)
		for flame_index in 5:
			var flame := _mesh_cone(0.42, 1.2 + float(flame_index % 3) * 0.45, Color("ef8c4c"), 5)
			flame.mesh.material = _glow_material(Color("ef8c4c"))
			var angle := TAU * float(flame_index) / 5.0
			flame.position = Vector3(cos(angle) * 2.15, 0.65, sin(angle) * 2.15)
			zone.add_child(flame)
		zone.visible = false
		add_child(zone)
		zone_nodes.append(zone)
	ping_node = Node3D.new()
	var ping_mesh := _mesh_box(Vector3(0.5, 3, 0.5), Color("f6e6a7"))
	ping_mesh.position.y = 1.5
	ping_node.add_child(ping_mesh)
	ping_node.visible = false
	add_child(ping_node)
	camera = Camera3D.new()
	camera.current = true
	camera.fov = 75
	camera.position = Vector3(47, 28, 47)
	add_child(camera)
	camera.look_at(Vector3(0, 1, 0))
	_build_spell_fx()

func _build_ui() -> void:
	var layer := CanvasLayer.new()
	add_child(layer)
	overlay = PanelContainer.new()
	overlay.set_anchors_preset(Control.PRESET_CENTER)
	overlay.offset_left = -490
	overlay.offset_right = -30
	overlay.offset_top = -310
	overlay.offset_bottom = 310
	overlay.custom_minimum_size = Vector2(460, 620)
	overlay.add_theme_stylebox_override("panel", _panel_style(Color(0.055, 0.095, 0.12, 0.95), Color("cba473"), 12))
	layer.add_child(overlay)
	var content := VBoxContainer.new()
	content.add_theme_constant_override("separation", 10)
	overlay.add_child(content)
	var emblem := TextureRect.new()
	emblem.texture = load("res://logo.png")
	emblem.expand_mode = TextureRect.EXPAND_IGNORE_SIZE
	emblem.stretch_mode = TextureRect.STRETCH_KEEP_ASPECT_CENTERED
	emblem.custom_minimum_size = Vector2(96, 72)
	content.add_child(emblem)
	var title := Label.new()
	title.text = "ПЕПЕЛЬНЫЙ ПРЕДЕЛ"
	title.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	title.add_theme_color_override("font_color", Color("f0d6a8"))
	title.add_theme_font_size_override("font_size", 27)
	content.add_child(title)
	var subtitle := Label.new()
	subtitle.text = "МАГИЯ ПЕПЛА  ·  ПОСЛЕДНИЙ ДУЭТ"
	subtitle.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	subtitle.add_theme_color_override("font_color", Color("b9b7a6"))
	subtitle.add_theme_font_size_override("font_size", 12)
	content.add_child(subtitle)
	login_field = LineEdit.new()
	login_field.placeholder_text = "Логин (для игры с друзьями)"
	_style_input(login_field)
	content.add_child(login_field)
	password_field = LineEdit.new()
	password_field.placeholder_text = "Пароль"
	password_field.secret = true
	_style_input(password_field)
	content.add_child(password_field)
	class_field = OptionButton.new()
	for name in CLASSES:
		class_field.add_item(name)
	_style_button(class_field)
	content.add_child(class_field)
	var join := Button.new()
	join.text = "ВОЙТИ И НАЙТИ МАТЧ"
	_style_button(join)
	join.pressed.connect(_start_login)
	content.add_child(join)
	var bots := Button.new()
	bots.text = "БОЙ С БОТАМИ"
	_style_button(bots, true)
	bots.pressed.connect(func(): _start_login(true))
	content.add_child(bots)
	var register := Button.new()
	register.text = "СОЗДАТЬ АККАУНТ"
	_style_button(register)
	register.pressed.connect(_register)
	content.add_child(register)
	var mouse_options := HBoxContainer.new()
	mouse_options.alignment = BoxContainer.ALIGNMENT_CENTER
	mouse_options.add_theme_constant_override("separation", 24)
	content.add_child(mouse_options)
	var invert_x := CheckBox.new()
	invert_x.text = "Инверсия X"
	invert_x.button_pressed = invert_mouse_x
	invert_x.add_theme_color_override("font_color", Color("d0c5ae"))
	invert_x.toggled.connect(_set_invert_mouse_x)
	mouse_options.add_child(invert_x)
	var invert_y := CheckBox.new()
	invert_y.text = "Инверсия Y"
	invert_y.button_pressed = invert_mouse_y
	invert_y.add_theme_color_override("font_color", Color("d0c5ae"))
	invert_y.toggled.connect(_set_invert_mouse_y)
	mouse_options.add_child(invert_y)
	status_label = Label.new()
	status_label.text = "Бой с ботами доступен без логина и пароля"
	status_label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	status_label.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
	status_label.add_theme_color_override("font_color", Color("d0c5ae"))
	status_label.add_theme_font_size_override("font_size", 13)
	content.add_child(status_label)
	hud_panel = PanelContainer.new()
	hud_panel.set_anchors_preset(Control.PRESET_BOTTOM_WIDE)
	hud_panel.offset_left = 16
	hud_panel.offset_right = -16
	hud_panel.offset_top = -149
	hud_panel.offset_bottom = -12
	hud_panel.add_theme_stylebox_override("panel", _panel_style(Color(0.04, 0.08, 0.11, 0.84), Color("bd955d"), 8))
	layer.add_child(hud_panel)
	var hud_content := VBoxContainer.new()
	hud_content.add_theme_constant_override("separation", 8)
	hud_panel.add_child(hud_content)
	var rune_row := HBoxContainer.new()
	rune_row.add_theme_constant_override("separation", 8)
	hud_content.add_child(rune_row)
	for school in 4:
		var rune_card := PanelContainer.new()
		rune_card.custom_minimum_size.x = 118
		rune_card.add_theme_stylebox_override("panel", _rune_style(SCHOOL_COLORS[school]))
		rune_row.add_child(rune_card)
		var rune_label := Label.new()
		rune_label.text = "%s  0" % SCHOOL_NAMES[school]
		rune_label.add_theme_color_override("font_color", SCHOOL_COLORS[school])
		rune_label.add_theme_font_size_override("font_size", 14)
		rune_card.add_child(rune_label)
		mana_labels.append(rune_label)
	hud = Label.new()
	hud.add_theme_color_override("font_color", Color("f4e7cb"))
	hud.add_theme_font_size_override("font_size", 15)
	hud_content.add_child(hud)
	hud_panel.visible = false
	vitals_panel = PanelContainer.new()
	vitals_panel.set_anchors_preset(Control.PRESET_TOP_LEFT)
	vitals_panel.position = Vector2(16, 16)
	vitals_panel.custom_minimum_size = Vector2(318, 112)
	vitals_panel.add_theme_stylebox_override("panel", _panel_style(Color(0.04, 0.08, 0.11, 0.88), Color("bd955d"), 8))
	layer.add_child(vitals_panel)
	var vitals_content := VBoxContainer.new()
	vitals_content.add_theme_constant_override("separation", 4)
	vitals_panel.add_child(vitals_content)
	vitals_label = Label.new()
	vitals_label.text = "ПЕПЕЛЬНЫЙ ПРЕДЕЛ"
	vitals_label.add_theme_color_override("font_color", Color("f0d6a8"))
	vitals_content.add_child(vitals_label)
	health_bar = ProgressBar.new()
	health_bar.max_value = 100
	health_bar.show_percentage = false
	health_bar.custom_minimum_size.y = 15
	health_bar.add_theme_stylebox_override("background", _bar_style(Color("293139")))
	health_bar.add_theme_stylebox_override("fill", _bar_style(Color("c65b53")))
	vitals_content.add_child(health_bar)
	armor_bar = ProgressBar.new()
	armor_bar.max_value = 100
	armor_bar.show_percentage = false
	armor_bar.custom_minimum_size.y = 11
	armor_bar.add_theme_stylebox_override("background", _bar_style(Color("293139")))
	armor_bar.add_theme_stylebox_override("fill", _bar_style(Color("8faec6")))
	vitals_content.add_child(armor_bar)
	vitals_panel.visible = false
	stats_panel = PanelContainer.new()
	stats_panel.set_anchors_preset(Control.PRESET_TOP_RIGHT)
	stats_panel.offset_left = -290
	stats_panel.offset_right = -16
	stats_panel.offset_top = 78
	stats_panel.offset_bottom = 140
	stats_panel.add_theme_stylebox_override("panel", _rune_style(Color("8faec6")))
	layer.add_child(stats_panel)
	stats_label = Label.new()
	stats_label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	stats_label.add_theme_color_override("font_color", Color("dce9e8"))
	stats_panel.add_child(stats_label)
	stats_panel.visible = false
	pickup_panel = PanelContainer.new()
	pickup_panel.set_anchors_preset(Control.PRESET_CENTER_BOTTOM)
	pickup_panel.offset_left = -230
	pickup_panel.offset_right = 230
	pickup_panel.offset_top = -205
	pickup_panel.offset_bottom = -163
	pickup_panel.add_theme_stylebox_override("panel", _rune_style(Color("d4a86a")))
	layer.add_child(pickup_panel)
	pickup_label = Label.new()
	pickup_label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	pickup_label.add_theme_color_override("font_color", Color("f0d6a8"))
	pickup_panel.add_child(pickup_label)
	pickup_panel.visible = false
	crosshair = Label.new()
	crosshair.text = "+"
	crosshair.add_theme_font_size_override("font_size", 28)
	crosshair.set_anchors_preset(Control.PRESET_CENTER)
	crosshair.visible = false
	layer.add_child(crosshair)
	menu_button = Button.new()
	menu_button.text = "В МЕНЮ"
	menu_button.set_anchors_preset(Control.PRESET_TOP_RIGHT)
	menu_button.offset_left = -120
	menu_button.offset_right = -20
	menu_button.offset_top = 20
	menu_button.offset_bottom = 56
	menu_button.visible = false
	_style_button(menu_button)
	menu_button.pressed.connect(_return_to_menu)
	layer.add_child(menu_button)

func _return_to_menu() -> void:
	match_ready = false
	ticket = ""
	result_message = ""
	menu_button.visible = false
	overlay.visible = true
	hud_panel.visible = false
	vitals_panel.visible = false
	stats_panel.visible = false
	pickup_panel.visible = false
	crosshair.visible = false
	status_label.text = "Выберите режим и начните новый матч"
	Input.mouse_mode = Input.MOUSE_MODE_VISIBLE

func _start_login(with_bots: bool = false) -> void:
	if active_request:
		return
	if login_field.text.is_empty() and password_field.text.is_empty() and with_bots:
		await _start_guest_match()
		return
	if login_field.text.is_empty() or password_field.text.is_empty():
		status_label.text = "Введите логин и пароль или выберите бой с ботами без входа."
		return
	active_request = true
	bot_match = with_bots
	status_label.text = "Вход..."
	var response := await _request("POST", "/api/v1/pepelny-predel/auth/login", JSON.stringify({"login": login_field.text, "password": password_field.text}), [])
	if response.has("access_token"):
		access = str(response["access_token"])
		await _join_match()
	else:
		status_label.text = "Ошибка входа. Проверьте логин и пароль."
	active_request = false

func _start_guest_match() -> void:
	active_request = true
	bot_match = true
	status_label.text = "Подготовка гостевого боя..."
	var guest: Variant = null
	if FileAccess.file_exists(GUEST_FILE):
		guest = JSON.parse_string(FileAccess.get_file_as_string(GUEST_FILE))
	if guest is Dictionary and guest.has("login") and guest.has("password"):
		var response := await _request("POST", "/api/v1/pepelny-predel/auth/login", JSON.stringify(guest), [])
		if response.has("access_token"):
			access = str(response["access_token"])
		else:
			status_label.text = "Не удалось войти в гостевой аккаунт. Проверьте сеть."
			active_request = false
			return
	else:
		var crypto := Crypto.new()
		guest = {"login": "pepel_guest_" + crypto.generate_random_bytes(12).hex_encode(), "password": crypto.generate_random_bytes(24).hex_encode()}
		var response := await _request("POST", "/api/v1/pepelny-predel/auth/register", JSON.stringify(guest), [])
		if not response.has("access_token"):
			status_label.text = "Не удалось создать гостевой аккаунт. Проверьте сеть."
			active_request = false
			return
		access = str(response["access_token"])
		var file := FileAccess.open(GUEST_FILE, FileAccess.WRITE)
		if file != null:
			file.store_string(JSON.stringify(guest))
	await _join_match()
	active_request = false

func _join_match() -> void:
	status_label.text = "Создание боя с ботами..." if bot_match else "Поиск матча..."
	var joined := await _request("POST", "/api/v1/pepelny-predel/session", JSON.stringify({"class": class_field.selected, "mode": "bots" if bot_match else "pvp"}), ["Authorization: Bearer " + access])
	if joined.has("ticket"):
		ticket = str(joined["ticket"])
		status_time = 2.0
	else:
		status_label.text = "Поиск недоступен: " + str(joined.get("error", "ошибка"))

func _register() -> void:
	if active_request or login_field.text.is_empty() or password_field.text.length() < 8:
		status_label.text = "Нужны логин и пароль от 8 символов."
		return
	active_request = true
	var response := await _request("POST", "/api/v1/pepelny-predel/auth/register", JSON.stringify({"login": login_field.text, "password": password_field.text}), [])
	active_request = false
	if response.has("access_token"):
		status_label.text = "Аккаунт создан. Нажмите «Войти и найти матч»."
	else:
		status_label.text = "Не удалось создать аккаунт."

func _request(method: String, path: String, body: String, headers: Array[String]) -> Dictionary:
	var req := HTTPRequest.new()
	add_child(req)
	var method_id := HTTPClient.METHOD_GET if method == "GET" else HTTPClient.METHOD_POST
	var all_headers := ["Content-Type: application/json"]
	all_headers.append_array(headers)
	var error := req.request(server_url + path, all_headers, method_id, body)
	if error != OK:
		req.queue_free()
		return {"error": "network"}
	var result: Array = await req.request_completed
	req.queue_free()
	if int(result[0]) != HTTPRequest.RESULT_SUCCESS:
		return {"error": "network"}
	var parsed: Variant = JSON.parse_string((result[3] as PackedByteArray).get_string_from_utf8())
	return parsed if parsed is Dictionary else {"error": "invalid response"}

func _poll_status() -> void:
	if active_request:
		return
	active_request = true
	var response := await _request("GET", "/api/v1/pepelny-predel/session?class=" + str(class_field.selected), "", ["Authorization: Bearer " + ticket])
	if response.get("error","")=="invalid ticket":
		await _renew_ticket()
		active_request=false
		return
	if response.get("status", "") == "matched":
		local_slot = int(response.get("slot", 0))
		var host := str(response.get("udp_host", server_url.get_slice("://", 1).get_slice(":", 0).get_slice("/", 0)))
		udp.set_dest_address(host, int(response.get("udp_port", 8091)))
		match_ready = true
		prediction_ready = false
		prediction_sequences.fill(-1)
		remote_initialized.fill(false)
		_reset_remote_frames()
		cast_event_codes.fill(0)
		player_team_cache.fill(255)
		player_mark_cache.fill(255)
		camera_follow_slot = -1
		menu_button.visible = false
		result_message = ""
		last_snapshot_time = float(Time.get_ticks_msec()) / 1000.0
		overlay.visible = false
		hud_panel.visible = true
		vitals_panel.visible = true
		stats_panel.visible = true
		ping_ms = -1
		last_ack = -1
		_reset_packet_loss()
		crosshair.visible = true
		Input.mouse_mode = Input.MOUSE_MODE_CAPTURED
	else:
		status_label.text = "Ожидание игроков..."
	active_request = false

func _renew_ticket() -> void:
	var previous_ticket := ticket
	var response := await _request("POST", "/api/v1/pepelny-predel/session", JSON.stringify({"class": class_field.selected, "mode": "bots" if bot_match else "pvp"}), ["Authorization: Bearer " + access])
	if response.has("ticket"):
		ticket = str(response["ticket"])
		network_tick = 0
		_reset_packet_loss()
		prediction_ready = false
		prediction_sequences.fill(-1)
		remote_initialized.fill(false)
		_reset_remote_frames()
		cast_event_codes.fill(0)
		player_team_cache.fill(255)
		player_mark_cache.fill(255)
		camera_follow_slot = -1
		last_snapshot_time = float(Time.get_ticks_msec()) / 1000.0
		if response.get("status","")=="waiting" or ticket != previous_ticket:
			match_ready=false
			overlay.visible=true
			hud_panel.visible=false
			vitals_panel.visible=false
			stats_panel.visible=false
			pickup_panel.visible=false
			crosshair.visible=false
			status_label.text="Подключение к матчу..." if response.get("status","")=="matched" else "Поиск нового матча..."
			Input.mouse_mode=Input.MOUSE_MODE_VISIBLE
		return
	if response.get("error","")=="authentication failed":
		match_ready=false
		ticket=""
		overlay.visible=true
		hud_panel.visible=false
		vitals_panel.visible=false
		stats_panel.visible=false
		pickup_panel.visible=false
		crosshair.visible=false
		status_label.text="Сессия истекла. Войдите снова."
		Input.mouse_mode=Input.MOUSE_MODE_VISIBLE

func _resume_match() -> void:
	if active_request or access.is_empty():
		return
	active_request=true
	await _renew_ticket()
	active_request=false

func _unhandled_input(event: InputEvent) -> void:
	if match_ready and event is InputEventMouseMotion and Input.mouse_mode == Input.MOUSE_MODE_CAPTURED:
		_apply_mouse_motion(event.relative)
	if match_ready and event is InputEventKey and event.pressed and event.keycode == KEY_F:
		interact_until = float(Time.get_ticks_msec()) / 1000.0 + 0.18
	if event is InputEventKey and event.pressed and event.keycode == KEY_ESCAPE:
		Input.mouse_mode = Input.MOUSE_MODE_VISIBLE if Input.mouse_mode == Input.MOUSE_MODE_CAPTURED else Input.MOUSE_MODE_CAPTURED

func _apply_mouse_motion(relative: Vector2) -> void:
	yaw += relative.x * mouse_sensitivity * (-1.0 if invert_mouse_x else 1.0)
	pitch = clampf(pitch - relative.y * mouse_sensitivity * (-1.0 if invert_mouse_y else 1.0), -0.8, 0.4)

func _movement_direction() -> Vector2:
	var mx := float(Input.is_key_pressed(KEY_D)) - float(Input.is_key_pressed(KEY_A))
	var mz := float(Input.is_key_pressed(KEY_S)) - float(Input.is_key_pressed(KEY_W))
	return Vector2(mx, mz).normalized().rotated(yaw + PI / 2.0)

func _physics_process(_delta: float) -> void:
	if match_ready:
		_send_input(_movement_direction())

func _update_local_movement(delta: float) -> void:
	if not match_ready:
		return
	var direction := _movement_direction()
	for index in 4:
		if Input.is_key_pressed(KEY_3 + index):
			selected_school = index
	var region_keys := [KEY_7, KEY_8, KEY_9, KEY_0]
	if landing_seconds > 3:
		for index in 4:
			if Input.is_key_pressed(region_keys[index]):
				selected_region = index
				region_chosen = true
	var speed := _local_speed()
	if prediction_ready:
		var next_x: float = clampf(predicted_position.x + direction.x * speed * delta, -238.0, 238.0)
		if not _obstacle_at(Vector3(next_x, 0, predicted_position.z)):
			predicted_position.x = next_x
		var next_z: float = clampf(predicted_position.z + direction.y * speed * delta, -238.0, 238.0)
		if not _obstacle_at(Vector3(predicted_position.x, 0, next_z)):
			predicted_position.z = next_z

func _local_speed() -> float:
	return 0.0 if landing_seconds > 0 or local_state == 2 else 1.2 if local_state == 1 else 8.0 if Input.is_key_pressed(KEY_SHIFT) else 5.5

func _obstacle_at(point: Vector3) -> bool:
	for pillar in obstacle_points:
		if point.distance_to(pillar) < 2.1:
			return true
	for wall in wall_nodes:
		if wall.visible and point.distance_to(wall.position) < 2.4:
			return true
	return false

func _send_input(direction: Vector2) -> void:
	var bytes := StreamPeerBuffer.new()
	bytes.big_endian = false
	bytes.put_u8(1)
	bytes.put_data(ticket.hex_decode())
	sequence = (sequence + 1) % 65536
	sent_times[sequence] = float(Time.get_ticks_usec()) / 1000000.0
	prediction_positions[sequence % 256] = predicted_position
	prediction_sequences[sequence % 256] = sequence
	bytes.put_u16(sequence)
	bytes.put_u8(int(round(direction.x * 127)) & 255)
	bytes.put_u8(int(round(direction.y * 127)) & 255)
	bytes.put_u16(int(fposmod(yaw, TAU) * 65535.0 / TAU))
	var buttons := 0
	if Input.is_key_pressed(KEY_SHIFT): buttons |= 1
	if Input.is_mouse_button_pressed(MOUSE_BUTTON_LEFT): buttons |= 2
	if Input.is_key_pressed(KEY_Q): buttons |= 4
	if Input.is_key_pressed(KEY_E): buttons |= 8
	if Input.is_key_pressed(KEY_F) or float(Time.get_ticks_msec()) / 1000.0 < interact_until: buttons |= 16
	if Input.is_key_pressed(KEY_1): buttons |= 32
	if Input.is_key_pressed(KEY_2): buttons |= 64
	if Input.is_key_pressed(KEY_G): buttons |= 128 | (selected_school << 8)
	if Input.is_mouse_button_pressed(MOUSE_BUTTON_MIDDLE): buttons |= 1024
	if region_chosen and landing_seconds > 3: buttons |= 8192 | (selected_region << 14)
	if spell_fx_cooldown <= 0.0 and local_state == 0 and landing_seconds == 0 and result_message.is_empty():
		var skill := -1
		if buttons & 4 and current_spells[0] > 0 and current_cool[0] <= 0.0:
			skill = current_spells[0] - 1
		elif buttons & 8 and current_spells[1] > 0 and current_cool[1] <= 0.0:
			skill = current_spells[1] - 1
		elif buttons & 2:
			skill = 8 + selected_school
		if skill >= 0 and (skill >= 8 or current_mana[int(skill / 2)] >= SPELL_COSTS[skill]):
			_spawn_spell_fx(skill, local_slot)
			spell_fx_cooldown = 0.27
	bytes.put_u16(buttons)
	var target_distance := 30.0 if buttons & 1024 else 6.0
	var target := predicted_position + Vector3(cos(yaw), 0, sin(yaw)) * target_distance
	bytes.put_u16(int(round(target.x * 10)) & 65535)
	bytes.put_u16(int(round(target.z * 10)) & 65535)
	bytes.put_u8(0)
	udp.put_packet(bytes.data_array)

func _loot_name(kind: int, value: int) -> String:
	match kind:
		0:
			return SPELLS[value]
		1:
			return "ману: " + SCHOOL_NAMES[value]
		2:
			return "броню"
		3:
			return "аптечку"
		4:
			return "бронепластину"
	return "предмет"

func _pickup_hint() -> String:
	if local_state != 0 or landing_seconds > 0:
		return ""
	var nearest := -1
	var distance := 4.5
	for index in loot_nodes.size():
		if not loot_nodes[index].visible:
			continue
		var kind := loot_kinds[index]
		var value := loot_values[index]
		if kind == 0 and (current_spells[0] == value + 1 or current_spells[1] == value + 1):
			continue
		if kind == 1 and current_mana[value] >= 12:
			continue
		if kind == 2 and current_armor >= 60:
			continue
		if kind == 3 and current_kits >= 2:
			continue
		if kind == 4 and current_plates >= 3:
			continue
		var item_distance := players[local_slot].position.distance_to(loot_nodes[index].position)
		if item_distance < distance:
			distance = item_distance
			nearest = index
	if nearest < 0:
		return ""
	if distance > 3.0:
		return "Подойдите ближе к предмету"
	if loot_kinds[nearest] == 0 and current_spells[0] > 0 and current_spells[1] > 0:
		return "F + Q / E — заменить заклинание: " + _loot_name(loot_kinds[nearest], loot_values[nearest])
	return "УДЕРЖИВАЙТЕ F — подобрать " + _loot_name(loot_kinds[nearest], loot_values[nearest])

func _process(delta: float) -> void:
	movement_frame_delta = delta
	spell_fx_cooldown = maxf(0.0, spell_fx_cooldown - delta)
	_update_spell_fx(delta)
	_update_cast_animations(delta)
	if not ticket.is_empty() and not match_ready:
		status_time += delta
		if status_time >= 2.0:
			status_time = 0.0
			_poll_status()
	if not match_ready:
		return
	packet_batch.clear()
	while udp.get_available_packet_count() > 0:
		packet_batch.append(udp.get_packet())
	if not packet_batch.is_empty():
		_read_latest_snapshot(packet_batch)
	if float(Time.get_ticks_msec()) / 1000.0 - last_snapshot_time > 3.0:
		_resume_match()
	_update_local_movement(delta)
	if prediction_ready:
		var local_player := players[local_slot]
		if local_player.position.distance_to(predicted_position) > 8.0:
			local_player.position = predicted_position
		else:
			local_player.position = local_player.position.lerp(predicted_position, 1.0 - exp(-24.0 * delta))
		local_player.rotation.y = -yaw
	_render_remote_players(delta)
	for i in loot_nodes.size():
		if loot_nodes[i].visible:
			loot_nodes[i].rotation.y += delta * 1.4
			loot_nodes[i].get_child(0).position.y = 0.5 + sin(float(Time.get_ticks_msec()) * 0.003 + float(i)) * 0.16
	var subject_slot := local_slot ^ 1 if local_state == 2 and players[local_slot ^ 1].visible else local_slot
	var center := _camera_center(players[subject_slot].position + Vector3(0, 1.5, 0), subject_slot, delta)
	var aiming := Input.is_mouse_button_pressed(MOUSE_BUTTON_RIGHT)
	_position_camera(center, aiming)
	hud_timer += delta
	if hud_timer >= 0.1:
		hud_timer = 0
		var no_snapshots := Time.get_ticks_msec() - int(last_snapshot_time * 1000.0) > 500
		var no_input_acks := last_input_ack_time > 0 and Time.get_ticks_msec() - last_input_ack_time > 500
		var down_text := "100%" if no_snapshots else "—" if down_loss_percent < 0 else "%d%%" % down_loss_percent
		var up_text := "100%" if no_input_acks else "—" if up_loss_percent < 0 else "%d%%" % up_loss_percent
		stats_label.text = "FPS %d   ·   PING %s\nПОТЕРИ UDP  ↓ %s   ↑ %s" % [Engine.get_frames_per_second(), "—" if ping_ms < 0 else "%d мс" % ping_ms, down_text, up_text]
		pickup_label.text = _pickup_hint()
		pickup_panel.visible = not pickup_label.text.is_empty() and result_message.is_empty()
		var a: String = "—" if current_spells[0] == 0 else SPELLS[current_spells[0] - 1]
		var b: String = "—" if current_spells[1] == 0 else SPELLS[current_spells[1] - 1]
		var condition := "НАБЛЮДЕНИЕ ЗА НАПАРНИКОМ" if local_state == 2 else "ВЫ УПАЛИ: %d с" % down_seconds if local_state == 1 else "ЗДОРОВЬЕ %d   БРОНЯ %d" % [current_hp, current_armor]
		if landing_seconds > 3:
			condition = "ВЫБОР ВЫСАДКИ: %d с · 7 крепость · 8 лес · 9 лагерь · 0 руины · выбран %d" % [landing_seconds - 3, selected_region + 1]
		elif landing_seconds > 0:
			condition = "ВЫСАДКА: бой через %d с" % landing_seconds
		vitals_label.text = "%s  ·  НАПАРНИК %d HP" % [condition, mate_hp]
		health_bar.value = current_hp
		armor_bar.value = current_armor
		for school in 4:
			mana_labels[school].text = "%s%s  %d" % ["◆ " if school == selected_school else "", SCHOOL_NAMES[school], current_mana[school]]
		hud.text = result_message if not result_message.is_empty() else "Q  %s  %.1f с       E  %s  %.1f с       ТУМАН  %.0f м\nWASD движение   ·   ЛКМ удар   ·   F подобрать/поднять   ·   3–6 школа   ·   G передать ману" % [a, current_cool[0], b, current_cool[1], fog_radius]

func _read_latest_snapshot(packets: Array[PackedByteArray]) -> void:
	var newest_packet := PackedByteArray()
	var newest_tick := network_tick
	for packet in packets:
		if packet.size() < 229 or packet[0] != 2:
			continue
		_record_snapshot_arrival(packet)
		var packet_tick: int = packet[1] | packet[2] << 8 | packet[3] << 16 | packet[4] << 24
		if packet_tick > newest_tick:
			newest_tick = packet_tick
			newest_packet = packet
	if not newest_packet.is_empty():
		_read_snapshot(newest_packet, true)

func _position_camera(center: Vector3, aiming: bool) -> void:
	var distance := 3.0 if aiming else 5.0
	var shoulder := Vector3(-sin(yaw), 0, cos(yaw)) * 0.8
	camera.position = center + shoulder + Vector3(-cos(yaw) * distance, distance * tan(0.25), -sin(yaw) * distance)
	camera.fov = 64 if aiming else 75
	var look_direction := Vector3(cos(yaw) * cos(pitch), sin(pitch), sin(yaw) * cos(pitch))
	camera.look_at(camera.position + look_direction)

func _read_snapshot(packet: PackedByteArray, arrival_recorded: bool = false) -> void:
	if packet.size() < 229 or packet[0] != 2:
		return
	if not arrival_recorded:
		_record_snapshot_arrival(packet)
	var reader := StreamPeerBuffer.new()
	reader.big_endian = false
	reader.data_array = packet
	reader.seek(1)
	var tick := reader.get_u32()
	if tick <= network_tick:
		return
	network_tick = tick
	var received_at := Time.get_ticks_msec()
	last_snapshot_time = float(received_at) / 1000.0
	var ack := reader.get_u16()
	if ack != last_ack and sent_times[ack] > 0.0:
		var sample := (float(Time.get_ticks_usec()) / 1000000.0 - sent_times[ack]) * 1000.0
		if sample >= 0.0 and sample < 3000.0:
			ping_ms = roundi(sample) if ping_ms < 0 else roundi(float(ping_ms) * 0.7 + sample * 0.3)
			last_ack = ack
	local_slot = reader.get_u8()
	var winner := reader.get_u8()
	var draw := reader.get_u8()
	var next_fog := float(reader.get_u16()) / 10.0
	if absf(next_fog - fog_radius) > 0.1:
		fog_radius = next_fog
		_update_fog_ring()
	current_spells[0] = reader.get_u8()
	current_spells[1] = reader.get_u8()
	current_kits = reader.get_u8()
	current_plates = reader.get_u8()
	for school in 4:
		current_mana[school] = reader.get_u8()
	var loot_count := reader.get_u8()
	var wall_count := reader.get_u8()
	var zone_count := reader.get_u8()
	landing_seconds = reader.get_u8()
	current_cool[0] = float(reader.get_u16()) / 10.0
	current_cool[1] = float(reader.get_u16()) / 10.0
	reader.get_u16()
	var input_mask := reader.get_u16()
	_record_input_loss(ack, input_mask, received_at)
	var frame_positions := PackedVector3Array()
	frame_positions.resize(PLAYERS)
	var frame_angles := PackedFloat32Array()
	frame_angles.resize(PLAYERS)
	for i in PLAYERS:
		var x := float(reader.get_16()) / 10.0
		var z := float(reader.get_16()) / 10.0
		var angle := float(reader.get_u16()) * TAU / 65535.0
		var hp := reader.get_u8()
		var armor := reader.get_u8()
		var state := reader.get_u8()
		var team := reader.get_u8()
		var marked := reader.get_u8()
		var cast_or_down := reader.get_u8()
		var target := Vector3(x, 0, z)
		frame_positions[i] = target
		frame_angles[i] = -angle
		if player_hp_cache[i] >= 0 and hp < player_hp_cache[i] and state != 2:
			_spawn_hit_fx(target)
		player_hp_cache[i] = hp
		players[i].visible = state != 2
		if i == local_slot:
			_reconcile_local_position(target, ack)
			current_hp = hp
			current_armor = armor
			local_state = state
			down_seconds = cast_or_down if state == 1 else 0
			crosshair.visible = state == 0
		else:
			var was_initialized := remote_initialized[i]
			if not remote_initialized[i] or players[i].position.distance_to(target) > 8.0:
				players[i].position = target
				players[i].rotation.y = -angle
				remote_initialized[i] = true
			if state == 0:
				if was_initialized and cast_or_down != cast_event_codes[i] and (cast_or_down & 15) > 0:
					_spawn_spell_fx((cast_or_down & 15) - 1, i)
				cast_event_codes[i] = cast_or_down
			if i == (local_slot ^ 1):
				mate_hp = hp
		if player_team_cache[i] != team or player_mark_cache[i] != marked:
			var body := players[i].get_child(0) as MeshInstance3D
			var material := body.mesh.material as StandardMaterial3D
			material.albedo_color = Color("f24c61") if marked == 1 else Color.from_hsv(float(team) / 8.0, 0.55, 0.85)
			player_team_cache[i] = team
			player_mark_cache[i] = marked
	remote_frame_ticks.append(tick)
	remote_frame_positions.append(frame_positions)
	remote_frame_angles.append(frame_angles)
	if remote_render_tick < 0.0:
		remote_render_tick = float(tick) - 6.0
	while remote_frame_ticks.size() > 8:
		remote_frame_ticks.remove_at(0)
		remote_frame_positions.pop_front()
		remote_frame_angles.pop_front()
	for i in loot_nodes.size():
		loot_nodes[i].visible = i < loot_count
		if i >= loot_count:
			continue
		var x := float(reader.get_16()) / 10.0
		var z := float(reader.get_16()) / 10.0
		var kind := reader.get_u8()
		var value := reader.get_u8()
		var appearance_changed := loot_kinds[i] != kind or loot_values[i] != value
		loot_kinds[i] = kind
		loot_values[i] = value
		loot_nodes[i].position = Vector3(x, 0, z)
		if appearance_changed:
			var cube := loot_nodes[i].get_child(0) as MeshInstance3D
			var cube_material := cube.mesh.material as StandardMaterial3D
			cube_material.albedo_color = SCHOOL_COLORS[int(value / 2)] if kind == 0 else SCHOOL_COLORS[value] if kind == 1 else Color("aab4b8") if kind == 2 else Color("d17878") if kind == 3 else Color("82a6bf")
	for i in wall_nodes.size():
		wall_nodes[i].visible = i < wall_count
		if i >= wall_count:
			continue
		var x := float(reader.get_16()) / 10.0
		var z := float(reader.get_16()) / 10.0
		var durability := reader.get_u8()
		wall_nodes[i].position = Vector3(x, 0, z)
	for i in zone_nodes.size():
		zone_nodes[i].visible = i < zone_count
		if i >= zone_count:
			continue
		var x := float(reader.get_16()) / 10.0
		var z := float(reader.get_16()) / 10.0
		var team := reader.get_u8()
		zone_nodes[i].position = Vector3(x, 0, z)
	var ping_x := float(reader.get_16()) / 10.0
	var ping_z := float(reader.get_16()) / 10.0
	var ping_seconds := reader.get_u8()
	ping_node.visible = ping_seconds > 0
	ping_node.position = Vector3(ping_x, 0, ping_z)
	if winner > 0 or draw > 0:
		result_message = "НИЧЬЯ" if draw > 0 else ("ПОБЕДА" if winner - 1 == local_slot / 2 else "МАТЧ ЗАВЕРШЁН")
		menu_button.visible = true
		Input.mouse_mode = Input.MOUSE_MODE_VISIBLE
		crosshair.visible = false

func _reconcile_local_position(server_position: Vector3, ack: int) -> void:
	if not prediction_ready or predicted_position.distance_to(server_position) > 8.0:
		predicted_position = server_position
		players[local_slot].position = server_position
		prediction_sequences.fill(-1)
		prediction_ready = true
		return
	if prediction_sequences[ack % 256] != ack:
		return
	var correction := server_position - prediction_positions[ack % 256]
	var error := correction.length()
	if error <= 0.35:
		return
	var applied := correction * (minf(error - 0.35, 0.18) / error)
	var direction := _movement_direction()
	if not direction.is_zero_approx():
		var forward := Vector3(direction.x, 0.0, direction.y)
		var opposing := -applied.dot(forward)
		var limit := _local_speed() * movement_frame_delta * 0.35
		if opposing > limit and opposing > 0.0:
			applied *= limit / opposing
	predicted_position += applied
	var pending := (sequence - ack + 65536) % 65536
	for offset in range(1, mini(pending, 255) + 1):
		var newer := (ack + offset) % 65536
		if prediction_sequences[newer % 256] == newer:
			prediction_positions[newer % 256] += applied

func _camera_center(subject_position: Vector3, subject_slot: int, delta: float) -> Vector3:
	if camera_follow_slot != subject_slot:
		camera_follow_position = subject_position
		camera_follow_slot = subject_slot
	else:
		camera_follow_position = camera_follow_position.lerp(subject_position, 1.0 - exp(-12.0 * delta))
	return camera_follow_position

func _reset_remote_frames() -> void:
	remote_frame_ticks.clear()
	remote_frame_positions.clear()
	remote_frame_angles.clear()
	remote_render_tick = -1.0

func _render_remote_players(delta: float) -> void:
	var frame_count := remote_frame_ticks.size()
	if frame_count < 2:
		return
	remote_render_tick = minf(remote_render_tick + delta * TICK_RATE, float(remote_frame_ticks[frame_count - 1]))
	var right := 1
	while right < frame_count - 1 and float(remote_frame_ticks[right]) < remote_render_tick:
		right += 1
	var left := right - 1
	var span := float(remote_frame_ticks[right] - remote_frame_ticks[left])
	var blend := clampf((remote_render_tick - float(remote_frame_ticks[left])) / span, 0.0, 1.0)
	for slot in PLAYERS:
		if slot == local_slot or not players[slot].visible:
			continue
		var from := remote_frame_positions[left][slot]
		var to := remote_frame_positions[right][slot]
		if from.distance_to(to) > 8.0:
			players[slot].position = from if blend < 0.5 else to
		else:
			players[slot].position = from.lerp(to, blend)
		players[slot].rotation.y = lerp_angle(remote_frame_angles[left][slot], remote_frame_angles[right][slot], blend)

func _reset_packet_loss() -> void:
	down_snapshot_times.clear()
	up_loss_samples.clear()
	input_loss_cursor = -1
	last_input_ack = -1
	last_input_ack_time = 0
	down_loss_percent = -1
	up_loss_percent = -1

func _record_snapshot_arrival(packet: PackedByteArray) -> void:
	var tick: int = packet[1] | packet[2] << 8 | packet[3] << 16 | packet[4] << 24
	var received_at := Time.get_ticks_msec()
	down_snapshot_times[tick] = received_at
	var first_tick := tick
	var last_tick := tick
	for seen_tick in down_snapshot_times.keys():
		if received_at - int(down_snapshot_times[seen_tick]) > 5000:
			down_snapshot_times.erase(seen_tick)
		else:
			first_tick = mini(first_tick, int(seen_tick))
			last_tick = maxi(last_tick, int(seen_tick))
	if down_snapshot_times.size() >= 2:
		var expected := int((last_tick - first_tick) / 2.0) + 1
		down_loss_percent = roundi(100.0 * float(maxi(0, expected - down_snapshot_times.size())) / float(expected))

func _record_loss_sample(samples: Array[Vector3i], received_at: int, missing: int, total: int) -> void:
	samples.append(Vector3i(received_at, missing, total))
	while not samples.is_empty() and received_at - samples[0].x > 5000:
		samples.pop_front()

func _loss_percent(samples: Array[Vector3i], received_at: int) -> int:
	var missing := 0
	var total := 0
	for sample in samples:
		if received_at - sample.x <= 5000:
			missing += sample.y
			total += sample.z
	return -1 if total == 0 else roundi(100.0 * float(missing) / float(total))

func _record_input_loss(ack: int, mask: int, received_at: int) -> void:
	if mask == 0:
		return
	if ack != last_input_ack:
		last_input_ack = ack
		last_input_ack_time = received_at
	var mature := (ack - 4 + 65536) % 65536
	if input_loss_cursor < 0:
		if ack < 5:
			return
		input_loss_cursor = mature
		return
	var count := (mature - input_loss_cursor + 65536) % 65536
	if count == 0:
		return
	if count > 12:
		input_loss_cursor = mature
		return
	var missing := 0
	for offset in range(1, count + 1):
		var sequence_number := (input_loss_cursor + offset) % 65536
		var lag := (ack - sequence_number + 65536) % 65536
		if lag >= 16 or mask & (1 << lag) == 0:
			missing += 1
	_record_loss_sample(up_loss_samples, received_at, missing, count)
	up_loss_percent = _loss_percent(up_loss_samples, received_at)
	input_loss_cursor = mature
