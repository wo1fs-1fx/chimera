// Runs before a page's own scripts (page_webgpu.go): what a WebGPU shader's compiler says, and what the graphics chip
// turns down and the page doesn't catch, as console errors that pageLog understands.
(() => {
	if (!self.GPUAdapter || !self.GPUDevice || !self.GPUDevice.prototype.createShaderModule) return;
	const say = (heard) => console.error("chimera-webgpu:" + JSON.stringify(heard));
	const ask = GPUAdapter.prototype.requestDevice, make = GPUDevice.prototype.createShaderModule;
	GPUAdapter.prototype.requestDevice = async function (...how) {
		const device = await ask.apply(this, how);
		let told = 0;
		device.addEventListener("uncapturederror", (e) => {
			const words = String((e.error && e.error.message) || e.error);
			// "[Invalid RenderPipeline] is invalid", once a frame, is only what came of an error told already, as a shader's is
			if (!words.includes("[Invalid ") && !words.startsWith("Error while parsing WGSL") && told++ < 5) say({ error: words.slice(0, 900) });
		});
		device.lost.then((lost) => { if (lost.reason !== "destroyed") say({ lost: String(lost.message).slice(0, 400) }); });
		return device;
	};
	GPUDevice.prototype.createShaderModule = function (about) {
		const shader = make.call(this, about);
		shader.getCompilationInfo().then((info) => {
			const wrong = info.messages.filter((m) => m.type === "error"), lines = String(about.code).split("\n");
			if (wrong.length) say({ name: about.label || "", more: Math.max(0, wrong.length - 3), shader: wrong.slice(0, 3).map((m) => ({ line: (lines[m.lineNum - 1] || "").slice(0, 2000), at: m.linePos, says: m.message })) });
		}, () => {});
		return shader;
	};
})();
