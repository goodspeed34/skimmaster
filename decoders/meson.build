project('skimmaster-decoders','c',version:'0.1.0',default_options:['c_std=gnu11','buildtype=release'])
cc=meson.get_compiler('c')
deps=[dependency('threads'),cc.find_library('m',required:false)]
if host_machine.system()=='windows'
 add_project_link_arguments('-static','-Wl,--stack,16777216',language:'c')
endif
fftw=cc.find_library('fftw3f',static:true)
common=files('common/ndjson.c','common/samples.c','common/ring_slot.c')
base=include_directories('common')
cw='third_party/libmorsedec/'
cs=[]
foreach f : ['decoder','frontend','band','signal','parallel','decode_compat','wfst_decode','statistics','word','message']
 cs+=files(cw+'src/'+f+'.c')
endforeach
executable('skimmaster-cw',common,cs,'cw-morsedec/main.c',include_directories:[base,include_directories(cw+'include',cw+'src',cw+'third_party/simde')],dependencies:deps+[fftw],c_args:['-DMORSEDEC_STATIC','-DMORSEDEC_BUILD'])
ft='third_party/ft8_lib/'
fs=[]
foreach f : ['constants','crc','decode','encode','ldpc','message','text']
 fs+=files(ft+'ft8/'+f+'.c')
endforeach
fs+=files(ft+'fft/kiss_fft.c',ft+'fft/kiss_fftr.c',ft+'common/monitor.c')
executable('skimmaster-ft8',common,fs,'ft8-ft8lib/main.c',include_directories:[base,include_directories(ft)],dependencies:deps)
ws='third_party/wsprd/'
wsources=[]
foreach f : ['fano','jelinek','tab','nhash','wsprsim_utils','wsprd_utils','wsprd']
 wsources+=files(ws+f+'.c')
endforeach
executable('skimmaster-wspr',common,wsources,'wspr-wsprd/main.c',include_directories:base,dependencies:deps+[fftw])

test('CW callsign validation', executable('cw-calls-test','cw-morsedec/calls_test.c'))
