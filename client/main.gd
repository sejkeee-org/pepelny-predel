extends Node3D

const PLAYERS := 16
const CLASSES := ["Пиромант", "Криомант", "Громовик", "Заступник"]
const SPELLS := ["Огненный плевок", "Кольцо жара", "Ледяное копьё", "Ледяная стена", "Громовой клин", "Ветровой толчок", "Теневая метка", "Призрачный шаг"]
const SCHOOL_COLORS := [Color("e77744"), Color("9edbe8"), Color("efc879"), Color("8d80c7")]
var server_url := "https://games.sejkeee.tech"
var access := ""
var ticket := ""
var udp := PacketPeerUDP.new()
var match_ready := false
var local_slot := 0
var sequence := 0
var yaw := 0.0
var pitch := -0.25
var status_time := 0.0
var send_time := 0.0
var network_tick := 0
var players: Array[Node3D] = []
var targets: Array[Vector3] = []
var camera: Camera3D
var overlay: PanelContainer
var login_field: LineEdit
var password_field: LineEdit
var class_field: OptionButton
var status_label: Label
var hud: Label
var crosshair: Label
var current_hp := 100
var current_armor := 0
var current_spells := [0, 0]
var current_cool := [0.0, 0.0]
var current_mana := [0, 0, 0, 0]
var loot_nodes: Array[Node3D] = []
var wall_nodes: Array[Node3D] = []
var zone_nodes: Array[Node3D] = []
var fog_radius := 240.0
var hud_timer := 0.0
var active_request := false

func _ready() -> void:
	for arg in OS.get_cmdline_user_args():
		if arg.begins_with("--server="):
			server_url = arg.trim_prefix("--server=").trim_suffix("/")
	_build_world()
	_build_ui()
	set_process(true)
	set_physics_process(true)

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

func _build_world() -> void:
	var world := WorldEnvironment.new()
	world.environment = Environment.new()
	world.environment.background_mode = Environment.BG_COLOR
	world.environment.background_color = Color("252d32")
	world.environment.ambient_light_source = Environment.AMBIENT_SOURCE_COLOR
	world.environment.ambient_light_color = Color("929a9a")
	world.environment.ambient_light_energy = 0.6
	add_child(world)
	var sun := DirectionalLight3D.new()
	sun.rotation_degrees = Vector3(-52, -30, 0)
	sun.light_energy = 0.75
	add_child(sun)
	var floor := _mesh_box(Vector3(480, 1, 480), Color("4a5554"))
	floor.position.y = -0.6
	add_child(floor)
	var areas := [Vector3(0, 0, 0), Vector3(0, 0, -145), Vector3(145, 0, 0), Vector3(0, 0, 145)]
	var colors := [Color("796b61"), Color("4b625a"), Color("77644d"), Color("617076")]
	for i in 4:
		var center: Vector3 = areas[i]
		var platform := _mesh_box(Vector3(48, 0.6, 48), colors[i])
		platform.position = center
		add_child(platform)
		for n in 12:
			var angle := float(n) * TAU / 12.0
			var pillar := _mesh_box(Vector3(2, 4 + float(n % 3), 2), colors[i].lightened(0.12))
			pillar.position = center + Vector3(cos(angle) * 32, 2, sin(angle) * 32)
			add_child(pillar)
	for i in PLAYERS:
		var character := Node3D.new()
		var body := _mesh_box(Vector3(1.1, 1.7, 0.7), Color.from_hsv(float(i / 2) / 8.0, 0.55, 0.85))
		body.position.y = 0.9
		character.add_child(body)
		var head := _mesh_box(Vector3(0.75, 0.7, 0.75), Color("c8b9a1"))
		head.position.y = 2.0
		character.add_child(head)
		character.visible = false
		add_child(character)
		players.append(character)
		targets.append(Vector3.ZERO)
	for i in 16:
		var loot := Node3D.new()
		var crystal := _mesh_box(Vector3(0.8, 0.8, 0.8), Color("d8754a"))
		crystal.position.y = 0.5
		loot.add_child(crystal)
		loot.visible = false
		add_child(loot)
		loot_nodes.append(loot)
	for i in 8:
		var wall := Node3D.new()
		var ice := _mesh_box(Vector3(4, 2.8, 0.35), Color("a4d8e8"))
		ice.position.y = 1.4
		wall.add_child(ice)
		wall.visible = false
		add_child(wall)
		wall_nodes.append(wall)
		var zone := Node3D.new()
		var danger := _mesh_box(Vector3(6, 0.08, 6), Color("e77744"))
		danger.position.y = 0.06
		zone.add_child(danger)
		zone.visible = false
		add_child(zone)
		zone_nodes.append(zone)
	camera = Camera3D.new()
	camera.current = true
	camera.fov = 75
	add_child(camera)

func _build_ui() -> void:
	var layer := CanvasLayer.new()
	add_child(layer)
	overlay = PanelContainer.new()
	overlay.set_anchors_preset(Control.PRESET_CENTER)
	overlay.custom_minimum_size = Vector2(390, 310)
	layer.add_child(overlay)
	var content := VBoxContainer.new()
	content.add_theme_constant_override("separation", 14)
	overlay.add_child(content)
	var title := Label.new()
	title.text = "ПЕПЕЛЬНЫЙ ПРЕДЕЛ"
	title.add_theme_font_size_override("font_size", 28)
	content.add_child(title)
	login_field = LineEdit.new()
	login_field.placeholder_text = "Логин"
	content.add_child(login_field)
	password_field = LineEdit.new()
	password_field.placeholder_text = "Пароль"
	password_field.secret = true
	content.add_child(password_field)
	class_field = OptionButton.new()
	for name in CLASSES:
		class_field.add_item(name)
	content.add_child(class_field)
	var join := Button.new()
	join.text = "ВОЙТИ И НАЙТИ МАТЧ"
	join.pressed.connect(_start_login)
	content.add_child(join)
	var register := Button.new()
	register.text = "СОЗДАТЬ АККАУНТ"
	register.pressed.connect(_register)
	content.add_child(register)
	status_label = Label.new()
	status_label.text = "16 игроков · 8 дуэтов · 1 победитель"
	content.add_child(status_label)
	hud = Label.new()
	hud.set_anchors_preset(Control.PRESET_BOTTOM_WIDE)
	hud.offset_top = -90
	hud.offset_bottom = -10
	hud.offset_left = 20
	layer.add_child(hud)
	hud.visible = false
	crosshair = Label.new()
	crosshair.text = "+"
	crosshair.add_theme_font_size_override("font_size", 28)
	crosshair.set_anchors_preset(Control.PRESET_CENTER)
	crosshair.visible = false
	layer.add_child(crosshair)

func _start_login() -> void:
	if active_request or login_field.text.is_empty() or password_field.text.is_empty():
		return
	active_request = true
	status_label.text = "Вход..."
	var response := await _request("POST", "/api/v1/pepelny-predel/auth/login", JSON.stringify({"login": login_field.text, "password": password_field.text}), [])
	if response.has("access_token"):
		access = str(response["access_token"])
		status_label.text = "Поиск матча..."
		var joined := await _request("POST", "/api/v1/pepelny-predel/session", JSON.stringify({"class": class_field.selected}), ["Authorization: Bearer " + access])
		if joined.has("ticket"):
			ticket = str(joined["ticket"])
			status_time = 2.0
		else:
			status_label.text = "Поиск недоступен: " + str(joined.get("error", "ошибка"))
	else:
		status_label.text = "Ошибка входа. Проверьте логин и пароль."
	active_request = false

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
	var response := await _request("GET", "/api/v1/pepelny-predel/session", "", ["Authorization: Bearer " + ticket])
	if response.get("status", "") == "matched":
		local_slot = int(response.get("slot", 0))
		var host := server_url.get_slice("://", 1).get_slice(":", 0).get_slice("/", 0)
		udp.set_dest_address(host, int(response.get("udp_port", 8091)))
		match_ready = true
		overlay.visible = false
		hud.visible = true
		crosshair.visible = true
		Input.mouse_mode = Input.MOUSE_MODE_CAPTURED
	else:
		status_label.text = "Ожидание игроков..."
	active_request = false

func _unhandled_input(event: InputEvent) -> void:
	if match_ready and event is InputEventMouseMotion and Input.mouse_mode == Input.MOUSE_MODE_CAPTURED:
		yaw -= event.relative.x * 0.003
		pitch = clamp(pitch - event.relative.y * 0.003, -0.8, 0.4)
	if event is InputEventKey and event.pressed and event.keycode == KEY_ESCAPE:
		Input.mouse_mode = Input.MOUSE_MODE_VISIBLE if Input.mouse_mode == Input.MOUSE_MODE_CAPTURED else Input.MOUSE_MODE_CAPTURED

func _physics_process(delta: float) -> void:
	if not match_ready:
		return
	var mx := float(Input.is_key_pressed(KEY_D)) - float(Input.is_key_pressed(KEY_A))
	var mz := float(Input.is_key_pressed(KEY_S)) - float(Input.is_key_pressed(KEY_W))
	var direction := Vector2(mx, mz).normalized().rotated(yaw + PI / 2.0)
	var speed := 8.0 if Input.is_key_pressed(KEY_SHIFT) else 5.5
	players[local_slot].position += Vector3(direction.x, 0, direction.y) * speed * delta
	players[local_slot].position.x = clamp(players[local_slot].position.x, -238, 238)
	players[local_slot].position.z = clamp(players[local_slot].position.z, -238, 238)
	send_time += delta
	if send_time >= 1.0 / 30.0:
		send_time = 0.0
		_send_input(direction)

func _send_input(direction: Vector2) -> void:
	var bytes := StreamPeerBuffer.new()
	bytes.big_endian = false
	bytes.put_u8(1)
	bytes.put_data(ticket.hex_decode())
	sequence = (sequence + 1) % 65536
	bytes.put_u16(sequence)
	bytes.put_u8(int(round(direction.x * 127)) & 255)
	bytes.put_u8(int(round(direction.y * 127)) & 255)
	bytes.put_u16(int(fposmod(yaw, TAU) * 65535.0 / TAU))
	var buttons := 0
	if Input.is_key_pressed(KEY_SHIFT): buttons |= 1
	if Input.is_mouse_button_pressed(MOUSE_BUTTON_LEFT): buttons |= 2
	if Input.is_key_pressed(KEY_Q): buttons |= 4
	if Input.is_key_pressed(KEY_E): buttons |= 8
	if Input.is_key_pressed(KEY_F): buttons |= 16
	if Input.is_key_pressed(KEY_1): buttons |= 32
	if Input.is_key_pressed(KEY_2): buttons |= 64
	bytes.put_u16(buttons)
	var target := players[local_slot].position + Vector3(cos(yaw), 0, sin(yaw)) * 6
	bytes.put_u16(int(round(target.x * 10)) & 65535)
	bytes.put_u16(int(round(target.z * 10)) & 65535)
	bytes.put_u8(0)
	udp.put_packet(bytes.data_array)

func _process(delta: float) -> void:
	if not ticket.is_empty() and not match_ready:
		status_time += delta
		if status_time >= 2.0:
			status_time = 0.0
			_poll_status()
	if not match_ready:
		return
	while udp.get_available_packet_count() > 0:
		_read_snapshot(udp.get_packet())
	for i in PLAYERS:
		if i != local_slot and players[i].visible:
			players[i].position = players[i].position.lerp(targets[i], minf(1.0, delta * 12.0))
	var center := players[local_slot].position + Vector3(0, 1.5, 0)
	var aiming := Input.is_mouse_button_pressed(MOUSE_BUTTON_RIGHT)
	var distance := 3.0 if aiming else 5.0
	var shoulder := Vector3(-sin(yaw), 0, cos(yaw)) * 0.8
	camera.position = center + shoulder + Vector3(-cos(yaw) * distance, 2.7 + pitch * 4, -sin(yaw) * distance)
	camera.fov = 64 if aiming else 75
	camera.look_at(center + Vector3(cos(yaw) * 8, pitch * 5, sin(yaw) * 8))
	hud_timer += delta
	if hud_timer >= 0.1:
		hud_timer = 0
		var a: String = "—" if current_spells[0] == 0 else SPELLS[current_spells[0] - 1]
		var b: String = "—" if current_spells[1] == 0 else SPELLS[current_spells[1] - 1]
		hud.text = "ЗДОРОВЬЕ %d   БРОНЯ %d   ТУМАН %.0f м   МАНА %d/%d/%d/%d\nQ %s (%.1f)    E %s (%.1f)\nWASD движение · мышь камера · ЛКМ импульс · F подобрать/поднять" % [current_hp, current_armor, fog_radius, current_mana[0], current_mana[1], current_mana[2], current_mana[3], a, current_cool[0], b, current_cool[1]]

func _read_snapshot(packet: PackedByteArray) -> void:
	if packet.size() < 224 or packet[0] != 2:
		return
	var reader := StreamPeerBuffer.new()
	reader.big_endian = false
	reader.data_array = packet
	reader.seek(1)
	var tick := reader.get_u32()
	if tick <= network_tick:
		return
	network_tick = tick
	var ack := reader.get_u16()
	local_slot = reader.get_u8()
	var winner := reader.get_u8()
	var draw := reader.get_u8()
	fog_radius = float(reader.get_u16()) / 10.0
	current_spells[0] = reader.get_u8()
	current_spells[1] = reader.get_u8()
	var kits := reader.get_u8()
	var plates := reader.get_u8()
	for school in 4:
		current_mana[school] = reader.get_u8()
	var loot_count := reader.get_u8()
	var wall_count := reader.get_u8()
	var zone_count := reader.get_u8()
	reader.get_u8()
	current_cool[0] = float(reader.get_u16()) / 10.0
	current_cool[1] = float(reader.get_u16()) / 10.0
	reader.get_u16()
	reader.get_u16()
	for i in PLAYERS:
		var x := float(reader.get_16()) / 10.0
		var z := float(reader.get_16()) / 10.0
		var angle := float(reader.get_u16()) * TAU / 65535.0
		var hp := reader.get_u8()
		var armor := reader.get_u8()
		var state := reader.get_u8()
		var team := reader.get_u8()
		var marked := reader.get_u8()
		reader.get_u8()
		var target := Vector3(x, 0, z)
		players[i].visible = state != 2
		if i == local_slot:
			players[i].position = players[i].position.lerp(target, 0.35) if players[i].position.distance_to(target) < 8 else target
			current_hp = hp
			current_armor = armor
		else:
			targets[i] = target
		players[i].rotation.y = -angle
		var body := players[i].get_child(0) as MeshInstance3D
		var material := body.mesh.material as StandardMaterial3D
		material.albedo_color = Color("f24c61") if marked == 1 else Color.from_hsv(float(team) / 8.0, 0.55, 0.85)
	for i in loot_nodes.size():
		loot_nodes[i].visible = i < loot_count
		if i >= loot_count:
			continue
		var x := float(reader.get_16()) / 10.0
		var z := float(reader.get_16()) / 10.0
		var kind := reader.get_u8()
		var value := reader.get_u8()
		loot_nodes[i].position = Vector3(x, 0, z)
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
	if winner > 0 or draw > 0:
		hud.text = "НИЧЬЯ" if draw > 0 else ("ПОБЕДА" if winner - 1 == local_slot / 2 else "МАТЧ ЗАВЕРШЁН")
